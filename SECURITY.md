# Security

Security fixes target the latest published release candidate. Older candidates are not maintained separately.

## Report privately

Use [GitHub private vulnerability reporting](https://github.com/TheWeeeen/ProxyFlow/security/advisories/new). Do not open a public issue containing credentials, active exploit details or personal data. Include version, platform, impact and a minimal reproduction with synthetic data.

## Private data

Never publish VPN keys, passwords, private subscription URLs, authentication files, `inventory.db` and WAL/SHM files, `supervisor.json`, exported profiles, HAR files or personal logs.

The database is not encrypted. Store it in your private user directory, not this checkout or a shared folder. CLI/API display responses exclude raw outgoing configurations and subscription URLs.

## Boundaries

Listeners and management bind to loopback. Management uses a session token and Host/Origin validation. Imported configurations do not execute system hooks or change OS routing. No eligible automatic route means rejection rather than direct fallback.

Optional selective TUN is an explicit exception to the default local-only behavior: it requires administrator/root privileges and temporarily configures OS routes and DNS handling. Selected rules use profile outbounds; unmatched traffic is DIRECT. A stopped or unavailable profile rejects matching traffic while TUN is active. If TUN fails to start or is disabled, application traffic is not protected by these rules. Check the separate TUN status. Domain sniffing cannot reliably identify encrypted DNS/ECH or existing sessions. Prefer one VPN/TUN at a time; abrupt termination can require a network/application restart. This is not a persistent system-wide kill switch. Traffic rules themselves may reveal private destinations, so keep exports and databases private.

These controls do not isolate arbitrary local applications or protect against an administrator or malware on the same host. Applications can bypass a configured proxy, and existing sessions can break when an exit changes. Public/free nodes are untrusted and must be explicitly permitted by a profile.

Probes use external measurement/service endpoints through nodes. Successful responses are reachability evidence, not proof of account access or anonymity. Mihomo is a separate checksum-verified component; application and engine updates must be evaluated separately.
