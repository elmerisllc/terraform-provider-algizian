# Changelog

All notable changes to this provider. The format follows [Keep a Changelog](https://keepachangelog.com/), versions follow [Semantic Versioning](https://semver.org/).

## Unreleased

- The provider is listed on the Terraform Registry and the OpenTofu registry; the README installs from there and keeps the manual install as a secondary section.

## 0.4.0 - 2026-12-14

- `algizian_tenant` has a new `max_scopes_per_request` argument: how many scopes one authorization or token request may carry (default 100, at most 500). Needs the server with the per-tenant scope limit; an older server answers 400 to the field.

## 0.3.0 - 2026-12-14

- `algizian_client` has a new `required_scopes` argument: scopes the person cannot switch off on the consent screen (the consent screen now shows one switch per scope; the tenant catalog's `essential` scopes and `openid` are required as well).

## 0.2.0 - 2026-12-14

- New resource `algizian_scope_catalog`: the plain-words descriptions of a tenant's own scopes (per language, with a default language and an `essential` flag) that the consent screen shows instead of the raw scope name. It owns the whole catalog; destroying it empties the catalog. Import with the tenant slug.
- `algizian_provider_credentials` accepts the providers `discord`, `github`, `twitch` and `linkedin` (client id and client secret); `algizian_tenant.providers` documents the opt-in providers.

- Documented installing a release without the Registry (download, verify the signature, local plugin folder) and added the public signing key as `KEYS.asc`.

## 0.1.0 - 2026-11-27

First release:

- Resources: `algizian_tenant`, `algizian_custom_domain`, `algizian_client`, `algizian_provider_credentials`, `algizian_email_settings`, `algizian_service_account`, `algizian_service_account_token`.
- Data sources: `algizian_tenant`, `algizian_tenants` (filter by tags), `algizian_providers`.
- Tags on tenants, clients, service accounts and their tokens.
- `locked` on tenants: the API refuses to delete a locked tenant.
- Authentication with an organization token; the organization is read from the token.
