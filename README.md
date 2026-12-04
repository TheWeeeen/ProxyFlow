# ProxyFlow

**VPN subscriptions in. Local proxies out.**

[![CI](https://github.com/TheWeeeen/ProxyFlow/actions/workflows/ci.yml/badge.svg)](https://github.com/TheWeeeen/ProxyFlow/actions/workflows/ci.yml)
[![Secret scan](https://github.com/TheWeeeen/ProxyFlow/actions/workflows/security.yml/badge.svg)](https://github.com/TheWeeeen/ProxyFlow/actions/workflows/security.yml)
[![Release](https://img.shields.io/github/v/release/TheWeeeen/ProxyFlow?include_prereleases)](https://github.com/TheWeeeen/ProxyFlow/releases)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**English** · [Русский](README.ru.md)

Turn VPN keys, subscriptions and configuration files into independent local HTTP CONNECT, SOCKS5 and mixed proxies. Give each application a stable port, select a server or a category, and let ProxyFlow choose and replace outgoing routes.

ProxyFlow runs Mihomo separately. By default it exposes local proxies without changing OS network settings. An optional selective TUN mode captures application traffic and sends matching domains, IPs or processes through a chosen profile; other traffic goes directly. TUN requires administrator/root privileges and temporarily changes OS routes and DNS handling.

```mermaid
flowchart LR
    A[Subscriptions and files] --> B[Servers and categories]
    B --> C[Mihomo]
    C --> D[127.0.0.1:1080 · Smart]
    C --> E[127.0.0.1:1081 · Germany]
    C --> F[127.0.0.1:1082 · GitHub]
```

## Features

- Multiple independent HTTP, SOCKS5 and mixed ports.
- Manual/dynamic categories by country, subscription, protocol, latency, approximate speed, success rate or service availability.
- Manual, smart, fastest, low latency, stable, failover, load balance and custom routing.
- Scheduled subscription refresh with validation and inventory rollback.
- Dashboard, CLI and authenticated local REST API.
- Windows x64 autostart checkbox in Settings: background proxies at user logon, no helper scripts required.
- Public-source Discovery with explicit opt-in and recent HTTPS validation before public nodes can be used.

Ports remain stable when routes change. Existing TCP/QUIC sessions may need to reconnect. No eligible route means rejection rather than direct fallback.

Before upgrading from rc.4, back up your data directory. This release migrates SQLite to schema 5; downgrading requires restoring the older database. Selective TUN remains experimental; see [validation](docs/testing.md).

## Install and run

Download from **[Releases](https://github.com/TheWeeeen/ProxyFlow/releases)**, verify `SHA256SUMS` and extract the archive completely.

**Windows x64:** open `ProxyFlow.exe`. Add subscriptions, create a group if needed, create a proxy and copy its address into your application. Closing the window stops its proxies. If WebView2 is missing, the application offers the Microsoft bootstrapper included in the archive.

**Windows ARM64, Linux and macOS:** use the CLI and browser dashboard. These platforms have cross-built CLI artifacts; runtime validation has primarily been performed on Windows x64. There is no native Linux/macOS desktop wrapper in this release.

```sh
proxyflow init
proxyflow install-engine
proxyflow import --file ./profile.yaml
proxyflow --json servers list
proxyflow proxy create --name browser --type socks5 --port 1080 --server SERVER_ID
proxyflow start
proxyflow dashboard
# Configure your application to use 127.0.0.1:1080.
proxyflow stop
```

In the Windows x64 archive, use `proxyflow-cli.exe`. Mihomo is installed separately from a pinned official release with SHA-256 verification. First-time setup requires internet access unless you provide an existing executable through `--mihomo` or `PROXYFLOW_MIHOMO`.

## Selective traffic rules

Open **Правила трафика** in the dashboard. Choose an existing proxy profile, add the YouTube/Discord presets or your own exact-domain, domain-suffix, IP/CIDR and process-name rules, then save. Rules run in order; the first match wins. Stopped or unavailable profiles reject matching traffic. Unmatched traffic uses DIRECT. Explicit local proxy ports keep their own outbound selection.

On Windows, restart `ProxyFlow.exe` as administrator before enabling **Выборочный TUN**. Restart the affected applications after enabling it. For Discord voice and YouTube QUIC, the selected server must support UDP. Domain presets are editable starting points; encrypted DNS/ECH and existing sessions can prevent domain matching. Discord's preset includes `Discord.exe` for dynamic voice endpoints. Use one VPN/TUN at a time initially. Disable the toggle or close ProxyFlow to stop its adapter. Abrupt termination may require a restart to restore networking; this is not a system-wide kill switch.

CLI: `proxyflow traffic show`, `traffic presets`, `traffic set --file rules.json`, `traffic enable`, `traffic disable`. The JSON contains `enabled` and `rules`, for example `{"enabled":false,"rules":[{"kind":"domain-suffix","value":"youtube.com","profile":"browser"}]}`. Store private rules outside the repository. See [validation and limitations](docs/testing.md).

## Imports

URI lists, Base64, Clash/Mihomo YAML/JSON, compatible sing-box outbounds, single-peer WireGuard `.conf` and supported inline OpenVPN `.ovpn` profiles.

Protocols include HTTP(S), SOCKS5, Shadowsocks, VLESS/REALITY, VMess, Trojan, Hysteria2, TUIC, AnyTLS and compatible XHTTP transport settings. Unsupported entries are reported; `import --strict` rejects the whole input on an error. External certificate files, unsupported OpenVPN TLS options, multipeer WireGuard `.conf` and native AmneziaWG profiles are not accepted. See the [detailed guide](README.ru.md).

## Privacy and security

Listeners and management bind to loopback. Management uses a session token and Host/Origin checks. Downloads use HTTPS, public-address validation and size/time limits.

Credentials and subscription URLs are stored **unencrypted** in local SQLite. Keep data directories and backups private. Probes contact external endpoints through tested nodes, consume traffic and expose the exit IP to those endpoints. Reachability is not proof of account access or anonymity. Applications can bypass a proxy they have not been configured to use.

Read [SECURITY.md](SECURITY.md). Never post real VPN keys, private subscription links, session files or databases.

## Development

Use Go 1.27.4 and Node.js 24. Build dashboard assets before compiling Go:

```sh
npm ci --prefix web
npm run build --prefix web
go build -o proxyflow ./cmd/proxyflow
go test ./...
go vet ./...
```

Use `.exe` on Windows. The desktop wrapper builds with `go build -ldflags '-H windowsgui' -o ProxyFlow.exe ./cmd/proxyflow-desktop` after the dashboard build.

Network fixtures require absolute paths in `PROXYFLOW_TEST_CLI` and `PROXYFLOW_TEST_MIHOMO`. Without them, those fixtures skip. Read [testing](docs/testing.md), [contributing](CONTRIBUTING.md) and [release packaging](scripts/release.ps1).

```text
cmd/        CLI and Windows desktop entry points
internal/   Application, domain, engine, storage and routing
web/        React + TypeScript dashboard embedded in Go
tests/      CLI, protocol and browser fixtures
scripts/    Cross-platform release packaging
docs/       Validation and publication audit
.github/    CI, dependency updates and contribution templates
```

[Architecture](ARCHITECTURE.md) · [Changelog](CHANGELOG.md) · [Publication audit](docs/security-audit.md)

## License

ProxyFlow source is [MIT](LICENSE) licensed. Mihomo is a separate GPL-3.0 component with its own distribution obligations. Third-party components retain their licenses; release archives include dependency notices. Hydrat was studied as an architectural reference; its source is not bundled here. See [third-party notices](THIRD_PARTY.md).
