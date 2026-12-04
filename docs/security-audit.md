# Publication audit

Date: 2026-12-03. Scope: the local source tree, three pre-publication commits and the six rc.4 release archives.

## Checks and findings

- Gitleaks v8.30.1 reported no secrets in the existing Git history or current files, with archive/decoding support enabled for the directory scan.
- Additional checks inspected reachable Git blobs, commit identities, binary strings and archive contents for personal emails, local user paths, saved session tokens and application data.
- No real VPN credentials, private subscription links, saved sessions or application databases were found in the publication set.
- A personal author/committer email was present in local commit metadata. Publication starts from a clean snapshot using the maintainer's GitHub noreply identity. The old history and internal planning notes remain local and are not pushed.
- Static test credentials are synthetic fixtures; actual certificates, protocol keys and peers are generated during tests.
- The release archives were checked for private-data markers and their SHA-256 values were verified. They contain application files and notices, not user data or Mihomo.

## Continuing controls

The repository includes Gitleaks defaults plus VPN URI/WireGuard key rules, a pinned scanner workflow, private-data ignore patterns, contribution/report templates and dependency-update configuration. Public GitHub security controls are configured separately from these source files.

This is a credential/privacy publication review, not a penetration test or a guarantee that every vulnerability or unknown secret format has been found. See SECURITY.md for runtime boundaries and private reporting.

## Update review: 2026-12-04, rc.6

The rc.6 review covers the publication source snapshot, the public history reachable from the release commit and the six platform release archives. Private subscriptions, the working inventory database, local session state and machine-specific proxy launchers stay outside the repository and release packages.

Gitleaks v8.30.1 scans the clean publication tree and intended Git history with redacted reports. An additional exact-match check compares publication files and unpacked release entries, including executable bytes, against the locally saved subscription URLs, device configuration credentials, management token and personal home-directory path. Values and reports containing private data are not published. Release contents and SHA-256 checksums are checked separately before publication.

This review complements the existing controls above. It does not certify third-party proxies, encrypt the local database or establish that experimental host TUN behavior has been validated; see docs/testing.md.
