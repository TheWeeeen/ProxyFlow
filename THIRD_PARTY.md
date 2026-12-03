# Third-party components

ProxyFlow's source is MIT licensed. Component licenses remain separate.

| Component | Role | License / source |
| --- | --- | --- |
| Mihomo | Separate proxy engine installed on demand | [GPL-3.0](https://github.com/MetaCubeX/mihomo/blob/v1.19.34/LICENSE) |
| modernc.org/sqlite | SQLite driver | [BSD-3-Clause](https://gitlab.com/cznic/sqlite/-/blob/master/LICENSE) and bundled SQLite notices |
| go.yaml.in/yaml/v3 | YAML parsing | [MIT and Apache-2.0 notices](https://github.com/yaml/go-yaml/blob/v3.0.4/LICENSE) |
| go-webview2 | Windows desktop bindings | [MIT](https://github.com/jchv/go-webview2/blob/master/LICENSE) |
| React, React DOM, Scheduler | Dashboard | [MIT](https://github.com/facebook/react/blob/main/LICENSE) |
| Microsoft Edge WebView2 | Windows runtime/bootstrapper | [Microsoft terms](https://developer.microsoft.com/legal/microsoft-edge-webview2/) |
| WireGuard Go and gVisor | Separate test fixture only | [MIT](https://github.com/WireGuard/wireguard-go/blob/master/LICENSE), [Apache-2.0](https://github.com/google/gvisor/blob/master/LICENSE) |

The release script collects dependency notices into `THIRD_PARTY_LICENSES.txt` and includes the Go standard-library license. Mihomo is not included in application archives: it is retrieved from its official pinned release with SHA-256 verification, or supplied by the user. If redistributing Mihomo, provide its notices and corresponding source in accordance with its license.

Hydrat was studied as an architecture reference. Its source is not included in ProxyFlow. Future code reuse must retain applicable copyright and license notices.
