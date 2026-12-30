# Used by GoReleaser — the alerthush binary is injected into the build context.
FROM gcr.io/distroless/static-debian12:nonroot
COPY alerthush /alerthush
USER nonroot:nonroot
ENTRYPOINT ["/alerthush"]
CMD ["--help"]
