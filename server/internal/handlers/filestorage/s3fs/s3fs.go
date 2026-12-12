// Package s3fs implements the FileStorage interface backed by S3 via
// aws-sdk-go-v2. It targets AWS S3 by default but also any S3-compatible store
// (MinIO, Cloudflare R2, Garage, Ceph/RGW, Backblaze B2) when a custom endpoint
// and/or path-style addressing are configured. Credentials default to the
// standard AWS chain (env, IAM role, shared config); static access/secret keys
// can be pinned via filestorage.Config for self-hosted deployments. The bucket,
// region, endpoint and credentials are all read from filestorage.Config.
package s3fs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	"github.com/google/uuid"

	"github.com/fclairamb/solidping/server/internal/handlers/filestorage"
)

const scheme = "s3://"

var errDeleteObjects = errors.New("delete objects")

// Backend writes blobs to an S3 bucket under an optional Prefix.
type Backend struct {
	Bucket string
	Prefix string
	Client *s3.Client
}

// New constructs a Backend from a fully-formed S3 client. Tests can pass a
// stubbed client; production wires through Register.
func New(bucket, prefix string, client *s3.Client) *Backend {
	return &Backend{Bucket: bucket, Prefix: prefix, Client: client}
}

// ErrBucketRequired is returned when the S3 backend is selected but no bucket is configured.
var ErrBucketRequired = errors.New("s3fs: S3Bucket is required")

// BuildClientOptions returns the LoadDefaultConfig options and the s3.Options
// mutators implied by cfg. It is pure — no network — so it is unit-testable.
//
// Region is always set. Static credentials are added only when both access and
// secret keys are present (otherwise the ambient AWS chain is used). A custom
// endpoint (and its path-style flag) is applied only when S3Endpoint is set,
// which is what makes MinIO/R2/Garage/Ceph work while leaving AWS-native
// behavior untouched by default.
func BuildClientOptions(cfg *filestorage.Config) ([]func(*awsconfig.LoadOptions) error, []func(*s3.Options)) {
	loadOpts := []func(*awsconfig.LoadOptions) error{awsconfig.WithRegion(cfg.S3Region)}
	if cfg.S3AccessKey != "" && cfg.S3SecretKey != "" {
		loadOpts = append(loadOpts, awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(cfg.S3AccessKey, cfg.S3SecretKey, ""),
		))
	}

	var s3Opts []func(*s3.Options)
	if cfg.S3Endpoint != "" {
		s3Opts = append(s3Opts, func(o *s3.Options) {
			o.BaseEndpoint = aws.String(cfg.S3Endpoint)
			o.UsePathStyle = cfg.S3UsePathStyle
		})
	}

	return loadOpts, s3Opts
}

// Register installs the S3 factory under the "s3://" scheme. Bootstrap calls
// this once at startup; the factory then resolves a client from configuration
// each time it's invoked (cheap — only on writes).
func Register() {
	filestorage.RegisterStorageFactory(scheme, func(cfg *filestorage.Config) (filestorage.FileStorage, error) {
		if cfg.S3Bucket == "" {
			return nil, ErrBucketRequired
		}

		loadOpts, s3Opts := BuildClientOptions(cfg)

		awsCfg, err := awsconfig.LoadDefaultConfig(context.Background(), loadOpts...)
		if err != nil {
			return nil, fmt.Errorf("s3fs: load aws config: %w", err)
		}

		client := s3.NewFromConfig(awsCfg, s3Opts...)

		return New(cfg.S3Bucket, cfg.S3Prefix, client), nil
	})
}

// objectKey assembles the bucket key from prefix + path.
func (b *Backend) objectKey(rel string) string {
	if b.Prefix == "" {
		return rel
	}

	return b.Prefix + "/" + rel
}

// WriteFile streams the bytes to PutObject (see seekableBody). The Content-Type from meta is
// preserved so a later GET serves the right type without re-checking.
func (b *Backend) WriteFile(
	ctx context.Context, orgUID uuid.UUID, group filestorage.GroupType, fileID string,
	reader io.Reader, meta filestorage.FileMetadata,
) (string, error) {
	rel := filestorage.BuildPath(orgUID, group, fileID)
	key := b.objectKey(rel)

	body, start, cleanup, err := seekableBody(reader)
	if err != nil {
		return "", err
	}
	defer cleanup()

	put := func() error {
		if _, seekErr := body.Seek(start, io.SeekStart); seekErr != nil {
			return fmt.Errorf("rewind body: %w", seekErr)
		}

		_, putErr := b.Client.PutObject(ctx, &s3.PutObjectInput{
			Bucket:      aws.String(b.Bucket),
			Key:         aws.String(key),
			Body:        body,
			ContentType: aws.String(meta.MimeType),
		})

		return putErr
	}

	err = put()
	if isInvalidRequest(err) {
		// The key is new and the request carries no encryption parameter, so
		// this answer cannot come from what was sent. Some S3-compatible
		// stores give it once in a while; the SDK does not retry a 400.
		slog.WarnContext(ctx, "S3 refused a write as an invalid request, retrying once",
			"group", group, "error", err)

		err = put()
	}

	if err != nil {
		return "", fmt.Errorf("put object: %w", err)
	}

	return scheme + rel, nil
}

// seekableBody returns reader as an io.ReadSeeker, which PutObject needs for
// its Content-Length, its checksum and a retry, without holding the object in
// memory. A reader that already seeks (an open file) is used as it is; any
// other is streamed to a temporary file first, removed by the returned
// cleanup. Memory use stays constant whatever the object size (agent image
// layers are tens of MB).
func seekableBody(reader io.Reader) (io.ReadSeeker, int64, func(), error) {
	if seeker, ok := reader.(io.ReadSeeker); ok {
		start, err := seeker.Seek(0, io.SeekCurrent)
		if err != nil {
			return nil, 0, nil, fmt.Errorf("locate body: %w", err)
		}

		return seeker, start, func() {}, nil
	}

	spool, err := os.CreateTemp("", "solidping-s3-upload-*")
	if err != nil {
		return nil, 0, nil, fmt.Errorf("create upload spool: %w", err)
	}

	cleanup := func() {
		_ = spool.Close()
		_ = os.Remove(spool.Name())
	}

	if _, err := io.Copy(spool, reader); err != nil {
		cleanup()

		return nil, 0, nil, fmt.Errorf("spool body: %w", err)
	}

	return spool, 0, cleanup, nil
}

// isInvalidRequest reports whether the store answered with the generic
// InvalidRequest error code.
func isInvalidRequest(err error) bool {
	var apiErr smithy.APIError

	return errors.As(err, &apiErr) && apiErr.ErrorCode() == "InvalidRequest"
}

// ReadFile returns the object's body. The caller is responsible for closing
// the returned ReadCloser.
func (b *Backend) ReadFile(
	ctx context.Context, orgUID uuid.UUID, group filestorage.GroupType, fileID string,
) (io.ReadCloser, *filestorage.FileMetadata, error) {
	rel := filestorage.BuildPath(orgUID, group, fileID)
	key := b.objectKey(rel)

	out, err := b.Client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(b.Bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		var nsk *types.NoSuchKey
		if errors.As(err, &nsk) {
			return nil, nil, filestorage.ErrFileNotFound
		}

		return nil, nil, fmt.Errorf("get object: %w", err)
	}

	meta := &filestorage.FileMetadata{}
	if out.ContentType != nil {
		meta.MimeType = *out.ContentType
	}

	if out.ContentLength != nil {
		meta.Size = *out.ContentLength
	}

	return out.Body, meta, nil
}

// DeleteFile removes the object. S3 answers a delete of a missing key with
// success, which is exactly the "already gone is fine" contract.
func (b *Backend) DeleteFile(
	ctx context.Context, orgUID uuid.UUID, group filestorage.GroupType, fileID string,
) error {
	key := b.objectKey(filestorage.BuildPath(orgUID, group, fileID))

	if _, err := b.Client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(b.Bucket),
		Key:    aws.String(key),
	}); err != nil {
		return fmt.Errorf("delete object: %w", err)
	}

	return nil
}

// deleteBatchSize is the most keys one DeleteObjects call takes.
const deleteBatchSize = 1000

// DeletePrefix lists the objects under prefix+orgUID/group/prefix and deletes
// them in batches of deleteBatchSize. A key the store fails to delete is an
// error, after the rest of the batch went.
func (b *Backend) DeletePrefix(
	ctx context.Context, orgUID uuid.UUID, group filestorage.GroupType, prefix string,
) (int, error) {
	if err := filestorage.ValidatePrefix(prefix); err != nil {
		return 0, err
	}

	// BuildPath with an empty fileID already ends with "/", so an empty prefix
	// never matches a neighboring group whose name starts the same.
	keyPrefix := b.objectKey(filestorage.BuildPath(orgUID, group, prefix))

	paginator := s3.NewListObjectsV2Paginator(b.Client, &s3.ListObjectsV2Input{
		Bucket: aws.String(b.Bucket),
		Prefix: aws.String(keyPrefix),
	})

	deleted := 0

	for paginator.HasMorePages() {
		page, err := paginator.NextPage(ctx)
		if err != nil {
			return deleted, fmt.Errorf("list objects: %w", err)
		}

		for start := 0; start < len(page.Contents); start += deleteBatchSize {
			batch := page.Contents[start:min(start+deleteBatchSize, len(page.Contents))]

			ids := make([]types.ObjectIdentifier, 0, len(batch))
			for i := range batch {
				ids = append(ids, types.ObjectIdentifier{Key: batch[i].Key})
			}

			out, err := b.Client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
				Bucket: aws.String(b.Bucket),
				Delete: &types.Delete{Objects: ids, Quiet: aws.Bool(true)},
			})
			if err != nil {
				return deleted, fmt.Errorf("delete objects: %w", err)
			}

			deleted += len(ids) - len(out.Errors)

			if len(out.Errors) > 0 {
				return deleted, fmt.Errorf("%w: %d objects not deleted", errDeleteObjects, len(out.Errors))
			}
		}
	}

	return deleted, nil
}

// ParseURI splits "s3://orgUID/group/fileID" back into its parts.
func (b *Backend) ParseURI(uri string) (uuid.UUID, filestorage.GroupType, string, error) {
	prefix, rest, err := filestorage.SchemeFromURI(uri)
	if err != nil {
		return uuid.Nil, "", "", err
	}

	if prefix != scheme {
		return uuid.Nil, "", "", filestorage.ErrInvalidURI
	}

	return filestorage.ParsePath(rest)
}
