package credentials

// Job secrets: the values of a queued job that carry a credential (a one-time
// token in a link, a verification code) and so must not sit in the job's
// `config` column in clear. The `jobs` table keeps a finished job for days, and
// the server only stores a hash of those tokens anywhere else: a database copy
// must not hand out working links through the job queue (spec 2026-12-18-14).
//
// A job with no organization seals under the system DEK, an org's job under
// the org DEK. Without a master key, the values go into a v3 plaintext
// envelope: the documented fallback, which protects nothing at rest (the JWT
// signing key is in clear then too) but keeps one code path.

import (
	"context"
	"errors"
	"fmt"
)

// Job secret errors.
var (
	// ErrJobSecretsUnavailable: a sealed envelope reached a process with no
	// job secrets service.
	ErrJobSecretsUnavailable = errors.New("job secrets service not configured")
	// ErrJobSecretsBadTemplateData: the readable template data cannot take the
	// sealed values (it is not a JSON object).
	ErrJobSecretsBadTemplateData = errors.New("template data is not an object")
)

// SystemScopeSealer seals with the system DEK. *SystemSealer implements it.
type SystemScopeSealer interface {
	Enabled() bool
	Seal(ctx context.Context, plaintext map[string]any) (string, error)
	Open(ctx context.Context, envelope string) (map[string]any, error)
}

// JobSecrets seals and opens the credential-bearing values of a job.
type JobSecrets struct {
	org    Service
	system SystemScopeSealer
}

// NewJobSecrets builds the job secrets service over the org credentials
// service and the system sealer. Either may be nil, or disabled: values are
// then stored in a plaintext envelope.
func NewJobSecrets(org Service, system SystemScopeSealer) *JobSecrets {
	return &JobSecrets{org: org, system: system}
}

// Seal encrypts values for a job of orgUID ("" for a system job). A nil
// receiver, or a server without a master key, writes a plaintext envelope.
func (j *JobSecrets) Seal(ctx context.Context, orgUID string, values map[string]any) (string, error) {
	var (
		envelope string
		err      error
	)

	switch {
	case j == nil:
		envelope, err = SealPlaintext(values)
	case orgUID != "" && j.org != nil && j.org.Enabled():
		envelope, err = j.org.EncryptForOrg(ctx, orgUID, values)
	case orgUID == "" && j.system != nil && j.system.Enabled():
		envelope, err = j.system.Seal(ctx, values)
	default:
		envelope, err = SealPlaintext(values)
	}

	if err != nil {
		return "", fmt.Errorf("seal job secrets: %w", err)
	}

	return envelope, nil
}

// Open decrypts an envelope written by Seal for a job of orgUID.
func (j *JobSecrets) Open(ctx context.Context, orgUID, envelope string) (map[string]any, error) {
	if IsPlaintextEnvelope(envelope) {
		return OpenPlaintext(envelope)
	}

	var (
		values map[string]any
		err    error
	)

	switch {
	case j == nil:
		err = ErrJobSecretsUnavailable
	case orgUID != "":
		if j.org == nil {
			err = ErrJobSecretsUnavailable

			break
		}

		values, err = j.org.DecryptForOrg(ctx, orgUID, envelope)
	default:
		if j.system == nil {
			err = ErrJobSecretsUnavailable

			break
		}

		values, err = j.system.Open(ctx, envelope)
	}

	if err != nil {
		return nil, fmt.Errorf("open job secrets: %w", err)
	}

	return values, nil
}

// OpenTemplateData returns data with the values sealed in envelope merged in,
// the way an email template must see them. An empty envelope returns data
// unchanged. data must be nil or a JSON object (map[string]any), which is what
// a job config decodes to.
func (j *JobSecrets) OpenTemplateData(ctx context.Context, orgUID, envelope string, data any) (any, error) {
	if envelope == "" {
		return data, nil
	}

	merged := map[string]any{}

	switch typed := data.(type) {
	case nil:
	case map[string]any:
		for key, value := range typed {
			merged[key] = value
		}
	default:
		return nil, fmt.Errorf("%w: %T", ErrJobSecretsBadTemplateData, data)
	}

	secrets, err := j.Open(ctx, orgUID, envelope)
	if err != nil {
		return nil, err
	}

	for key, value := range secrets {
		merged[key] = value
	}

	return merged, nil
}
