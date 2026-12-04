# `make dist` compiles the three binaries on the runner first. This stage only copies them, so buildx
# needs no QEMU emulation.
FROM gcr.io/distroless/static:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

ARG TARGETARCH
COPY dist/linux-${TARGETARCH}/manager dist/linux-${TARGETARCH}/signup dist/linux-${TARGETARCH}/auditor /

USER 65532:65532
EXPOSE 8080
# The signup and auditor workloads override this with their own command.
ENTRYPOINT ["/manager"]
