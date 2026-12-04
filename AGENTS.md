# Working on ProxyFlow

- Read README.md, ARCHITECTURE.md and CONTRIBUTING.md before changing behavior.
- Build React assets before compiling Go. Keep domain routing independent of the UI, engine and database.
- Preserve loopback listeners, authenticated management, explicit public-node opt-in and fail-closed routing.
- Never execute imported hooks or change OS proxy settings. OS DNS/routes may change only through the user's explicit, optional selective TUN mode; it is disabled by default. Never enable host TUN in ordinary automated tests.
- Keep raw configurations, private URLs and credentials out of display output, logs, screenshots and Git.
- Use generated credentials and controlled loopback peers in tests. Put application data outside this repository.
- Run go test ./... and go vet ./... for meaningful core changes. Run network fixtures with the CLI and Mihomo; report skipped tests honestly.
- Build TypeScript after dashboard changes and use tests/ui_smoke.py where appropriate.
- Use focused Conventional Commits. Do not publish or push unless requested by the user.
