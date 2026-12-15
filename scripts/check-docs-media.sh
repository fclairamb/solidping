#!/bin/sh
# Keeps the docs media from growing the repository: git keeps every version of
# a binary forever, and the docs live in this repository (web/docs).
#
# Limits (bytes): an image at most 300 KB, a video at most 3 MB. Compress
# before committing (oxipng/pngquant, JPEG or WebP for photos, at most 1600 px
# wide; `ffmpeg -i in.mp4 -c:v libx264 -crf 24 -an out.mp4` for a video).
# A bigger file does not belong in the repository: host it elsewhere.
set -eu

root="${1:-web/docs}"
image_max=307200
video_max=3145728
status=0

check() {
	limit="$1"
	shift
	# shellcheck disable=SC2068
	find "$root" \( -name node_modules -o -name build -o -name .docusaurus \) -prune -o \
		-type f \( $@ \) -size +"${limit}"c -print |
		while IFS= read -r file; do
			size=$(wc -c <"$file" | tr -d ' ')
			echo "$file: $size bytes, limit $limit" >&2
		done
}

images=$(check "$image_max" -name '*.png' -o -name '*.jpg' -o -name '*.jpeg' -o -name '*.webp' -o -name '*.gif' -o -name '*.svg' -o -name '*.avif' 2>&1)
videos=$(check "$video_max" -name '*.mp4' -o -name '*.webm' -o -name '*.mov' 2>&1)

if [ -n "$images" ]; then
	echo "Docs images above the size limit:" >&2
	echo "$images" >&2
	status=1
fi

if [ -n "$videos" ]; then
	echo "Docs videos above the size limit:" >&2
	echo "$videos" >&2
	status=1
fi

if [ "$status" -eq 0 ]; then
	echo "docs media check passed"
fi

exit "$status"
