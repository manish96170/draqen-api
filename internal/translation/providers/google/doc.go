// Package google is the Google Cloud Translation v3 (basic) adapter. It speaks plain HTTPS through the safehttp
// client and imports no Google SDK. Credentials are a bearer token source (see NewServiceAccountToken); v3 does not
// accept API keys. Native glossaries are not supported (D-F24-1).
package google
