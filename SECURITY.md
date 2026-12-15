# Security

Report vulnerabilities privately through the repository's Security tab. If private reporting is unavailable, contact [AppForge Solution Kft.](https://appforge.hu) to arrange a private channel. Include the affected version, impact and a minimal reproduction with synthetic data. Keep credentials, parcel numbers, labels and recipient details out of public issues.

Use the latest release and keep Go and Laravel Go patched. Load carrier credentials from a secret store or the application environment. Restrict endpoint overrides to trusted configuration and use HTTPS outside local tests. Packeta feed URLs contain the feed key. Redact URLs in proxies, traces and HTTP logs.

Treat labels, manifests, pickup details and tracking history as private customer data. Authorize access per order and account. After a timeout, reconcile the order with the carrier before issuing another creation or manifest request.

