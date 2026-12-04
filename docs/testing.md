# Validation

## Native Windows autostart, 0.1.0-rc.6

The Settings checkbox is backed by the authenticated autostart API and the native Windows Run entry. Unit tests use an isolated HKCU test key rather than the real startup key and cover path quoting, repeated toggles, current-data ownership and missing distribution files. API tests cover persistence, write failures, unsupported platforms and read errors without blocking the dashboard. Playwright checks enabling, reload, disabling and a failed save with the OS endpoint mocked, so UI tests never alter host startup. The packaged desktop EXE also starts the isolated CLI/Mihomo fixture using `--background --dir` without WebView2 or a helper script.

## Selective routing, 0.1.0-rc.6

Windows x64, Go 1.27.4, Mihomo v1.19.34:

- Rule normalization rejects injection, invalid domains, default CIDR routes and duplicates. SQLite tests cover persistence, missing profiles and deletion protection. API/supervisor tests cover privilege refusal, disabling and a saved TUN preference without privileges.
- The real pinned engine accepts the generated TUN/DNS/sniffer configuration through `mihomo -t`. Runtime fixtures turn **TUN off** and exercise the same global rule list through an isolated loopback HTTP listener: selected domains, IPv4 and IPv6 use the expected upstream, unmatched connections use DIRECT, and a stopped profile rejects matched traffic. An explicit local proxy still uses its own outbound.
- Playwright exercises Discord/YouTube presets, CIDR normalization, saving and reloading rules, disabled TUN state and mobile layout against the compiled application. Screenshots use synthetic fixtures.

The host TUN adapter, OS route/DNS installation and real Discord voice/YouTube traffic have **not** been exercised: ordinary tests deliberately avoid changing the developer computer's network. Those require an administrator-run check on the target machine and an outbound that supports UDP. Encrypted DNS/ECH, existing sessions and another active VPN can affect matching. Selective routing is introduced in rc.6; the older rc.4 release does not include it.

## Release candidate 0.1.0-rc.4

Local validation used Windows x64 and Mihomo v1.19.34. This is still a release candidate.

| Area | Evidence |
| --- | --- |
| HTTP/SOCKS5 and independent ports | Simultaneous traffic through controlled upstreams, stable-port switching and persistence |
| VLESS/REALITY, VMess, Shadowsocks, Trojan, Hysteria2, TUIC, AnyTLS | Application data passed through local protocol peers |
| WireGuard | Userspace peer, JSON/.conf import, deduplication and DNS inside the tunnel |
| OpenVPN, VLESS/XHTTP | Parsing and Mihomo validation; dedicated traffic fixtures are outstanding |
| Failure handling | Reserve selection, no-route rejection, unrelated profile continues serving |
| Subscriptions | Transactions, stale-update rejection, rollback and editable schedule |
| Dashboard | Compiled assets/API, partial file import, service categories, stable port, delayed port response, persistence and mobile width |
| Windows desktop | Unpacked executable opened embedded WebView2 with session bootstrap and ready engine; WebView2 was already installed |
| Linux/macOS/Windows ARM64 | CLI cross-builds; native execution is not asserted by Windows validation |

Go tests, go vet, the WireGuard module, TypeScript/Vite, npm audit, govulncheck and actionlint passed during rc.4 preparation. These are dated results, not a guarantee about future advisories. GitHub CI supplies current results after publication.

## Reproduce network tests

Build the dashboard and CLI, install the pinned engine, set absolute paths in `PROXYFLOW_TEST_CLI` and `PROXYFLOW_TEST_MIHOMO`, then run:

```sh
go test -count=1 ./...
go -C tests/wireguard test -count=1
go vet ./...
```

Fixtures skip when those variables are absent. They use generated credentials and loopback peers rather than provider accounts.

## Browser smoke test

Install the optional Python Playwright package and Chromium:

```sh
python -m pip install playwright
python -m playwright install chromium
python tests/ui_smoke.py --cli /absolute/path/to/proxyflow --mihomo /absolute/path/to/mihomo
```

The fixture uses temporary data, imports synthetic loopback profiles and stops its own instance. Screenshots default to `.cache/ui-smoke`; they must never contain real subscriptions or session data.
