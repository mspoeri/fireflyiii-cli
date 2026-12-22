# Packages the binaries built by `make dist`; the image build does not compile anything.
# The :nonroot variant of the base image already runs as user 65532:65532.
FROM gcr.io/distroless/static:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

ARG TARGETOS
ARG TARGETARCH
ARG APP=firefly

# --chmod because the executable bit does not survive the CI artifact transfer
COPY --chmod=0555 build/dist/${APP}_${TARGETOS}_${TARGETARCH} /app

ENTRYPOINT ["/app"]
