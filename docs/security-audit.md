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
