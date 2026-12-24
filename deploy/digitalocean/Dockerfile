# Built by DigitalOcean App Platform for the "Deploy to DigitalOcean" button
# (.do/deploy.template.yaml). The button only takes a Git source, so this file
# pulls the published image instead of building SolidPing from source: the
# build is a single layer pull. Renovate bumps the tag.
FROM ghcr.io/fclairamb/solidping:0.78
# The published image already runs as this nonroot user; stated for scanners.
USER 65532:65532
