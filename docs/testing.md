# Validation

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
