## Summary

<!-- What changed and why? -->

## Behaviour and compatibility

- [ ] CLI behaviour and exit codes are documented where changed.
- [ ] Engine API, OCI, Docker CLI or Compose compatibility implications are described.
- [ ] Unsupported behaviour and platform limitations are explicit.

## Verification

- [ ] `gofmt` has been applied to changed Go files.
- [ ] `go vet ./...` passes.
- [ ] `go test -race ./...` passes.
- [ ] Relevant integration, end-to-end or platform-specific tests pass.
- [ ] CI and security checks have been reviewed.

## Security review

- [ ] Untrusted paths, archive entries, symlinks and file types are validated.
- [ ] Privilege boundaries, namespaces, capabilities and mount behaviour were considered.
- [ ] Secrets are not written to logs, command arguments, image layers or world-readable files.
- [ ] Resource limits and failure cleanup are covered where relevant.
- [ ] No unrelated security suppression or alert dismissal was added.

## Documentation and operations

- [ ] User and operator documentation is updated.
- [ ] Configuration defaults, migration and rollback behaviour are explained.
- [ ] Metrics, events and actionable errors are updated where relevant.
- [ ] Roadmap or feature inventory status is updated only when the work meets its definition of done.

## Release notes

<!-- User-visible impact or "Not applicable". -->
