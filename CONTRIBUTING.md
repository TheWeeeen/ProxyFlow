# Contributing

Focused fixes and reproducible reports are welcome. Discuss substantial engine, storage or routing changes before implementation.

Use Go 1.27.4 and Node.js 24. Build dashboard assets before compiling Go:

```sh
npm ci --prefix web
npm run build --prefix web
go build -o proxyflow ./cmd/proxyflow
go test ./...
go vet ./...
```

Use `.exe` on Windows. Set `PROXYFLOW_TEST_CLI` and `PROXYFLOW_TEST_MIHOMO` to absolute paths for controlled fixtures, then run `go test -count=1 ./...` and `go -C tests/wireguard test -count=1`. Read [validation notes](docs/testing.md).

For pull requests:

- Explain before/after behavior and verification.
- Keep domain routing independent of the engine, GUI and database.
- Preserve loopback defaults, explicit public-node opt-in and rejection when routes are unavailable.
- Selective TUN must stay opt-in and require privileges. Ordinary tests must not install a host adapter or change OS routes/DNS; use configuration validation and controlled loopback rule fixtures.
- Run gofmt on changed Go files and build TypeScript after dashboard changes.
- Add behavior-focused regression coverage for import, routing, persistence or process-management changes.
- Use synthetic endpoints (`example.invalid`, loopback peers), generated fixture credentials and isolated data directories.
- Run `gitleaks git --redact --log-opts=--all` before pushing. Resolve findings instead of broadly excluding tests or directories.

Never commit private subscriptions, certificates, session tokens, databases, HAR files or personal logs. Security reports belong in [private vulnerability reporting](SECURITY.md).
