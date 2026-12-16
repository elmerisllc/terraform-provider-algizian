# Changelog

All notable changes to this provider, newest first. The format follows [Keep a Changelog](https://keepachangelog.com/), versions follow [Semantic Versioning](https://semver.org/). Every release has an entry here, and the text of a release's entry is also its release notes on GitHub. Until 1.0 a minor version (0.x.0) may add resources and arguments; read the "Upgrade notes" of an entry before you update.

## 0.6.0 - 2026-12-16

### Added

- `algizian_client` has a new argument `login_prompt`: `default` (the usual single sign-on) or `always`. With `always` every sign-in request of the client shows the sign-in screen, as if `prompt=login` were sent, even when the person has a live session, and `prompt=none` is answered with `login_required`. Use it for apps whose sign-out cannot end the browser session. Default `default`.
- `algizian_tenant` and `algizian_client` have a new argument `id_token_signed_response_alg`: the signing algorithm of the ID tokens and access tokens, exactly `RS256` or `ES256`. On a tenant it is the value new clients start with; on a client it is that client's own value. A client created without it takes the tenant's value (`RS256` when the tenant has none) and keeps it, so changing the tenant later does not change existing clients.
- The data source `algizian_tenant` has a new attribute `id_token_signed_response_alg`.

### Upgrade notes

- From 0.5.x there is nothing to change and a plan shows no changes: `id_token_signed_response_alg` is optional and, when you leave it out, the provider reads and keeps the value the tenant or client has on the server (so a tenant already set to `ES256` is not changed back). `login_prompt` defaults to `default`, which is what every client has unless it was switched to `always` by another tool; a client set to `always` outside Terraform will plan a change back to `default` until you set `login_prompt = "always"`.
- Needs the current Algizian service: the management API must accept `loginPrompt` and `idTokenSignedResponseAlg` (both live at id.algizian.com).
- `terraform init -upgrade` fetches 0.6.0. Pin `version = "~> 0.6"` to stay on this line.

## 0.5.0 - 2026-12-16

### Added

- `algizian_client` has a new argument `post_logout_redirect_uris`: the exact addresses (0 to 20) the end-session endpoint may send the person back to after sign-out. A client without any keeps the older rule that only an address on the same site is accepted.
- `algizian_tenant` branding block, new arguments:
  - `surface_color` (`#rrggbb`): the colour of the sign-in card. With it set, the API refuses a `text_color` that has less than 4.5:1 contrast on it.
  - `privacy_url` and `terms_url`: `https` links in the sign-in footer (up to 500 characters).
  - `custom_css`: your own style rules for the sign-in pages (up to 4000 characters). The API accepts a safe list of selectors and properties and refuses the whole text with an error that says why; it stores a cleaned-up form, and the provider treats text that differs only in spacing and a last semicolon as unchanged.
  - `texts`: wording of single screens per language, a map from the screen text (`login.title`, `consent.note`, and so on) to a map from a language tag to the text.
  - `logo_file`: path of a PNG, JPEG or WebP file that is uploaded as the tenant logo. The file is uploaded again when its content changes, and removing the argument removes the logo.
- `algizian_tenant` has a new read-only attribute `logo_sha256` (the hash of the uploaded logo file).
- New resource `algizian_test_user`: a test user of a tenant (verified email, signs in only through a one-time login link) for automated sign-in tests. The tenant's `providers` must include `test`. Every change replaces the user. Import with `<tenant>/<test user id>`.
- New resource `algizian_test_login_token`: a `test:login` token of one tenant, the narrow credential tests use to ask for a login link. The token is shown once by the API and kept in the state as a sensitive value; every change replaces it.
- Every argument added from 0.2.0 on says "Added in x.y.z" in its reference page.

### Changed

- The release notes of a GitHub release are the entry of this file for that version, and the README has an upgrade note for the move from the manually installed 0.1.0 binary to the Registry.
- The provider is listed on the Terraform Registry and the OpenTofu registry; the README installs from there and keeps the manual install as a secondary section.

### Upgrade notes

- From 0.4.x there is nothing to change: all new arguments are optional. `terraform init -upgrade` fetches 0.5.0.
- Needs the current Algizian service: the management API must accept `postLogoutRedirectUris`, the branding fields above and the logo upload (all live at id.algizian.com).
- A tenant that has a logo uploaded outside Terraform keeps it: `logo_file` only manages a logo that it set itself.

## 0.4.0 - 2026-12-14

### Added

- `algizian_tenant` has a new argument `max_scopes_per_request`: how many scopes one authorization or token request may carry (default 100, at most 500; a higher limit is set by Algizian support). A request over the limit fails with `invalid_scope`.

### Upgrade notes

- Needs the server with the per-tenant scope limit; an older server answers 400 to the field.

## 0.3.0 - 2026-12-14

### Added

- `algizian_client` has a new argument `required_scopes`: scopes the person cannot switch off on the consent screen. The consent screen shows one switch per scope; the tenant catalog's `essential` scopes and `openid` are required as well. Only matters when `first_party` is `false`.

### Upgrade notes

- Needs the server with consent switches: an older server answers 400 to the field, so the server comes first.

## 0.2.0 - 2026-12-14

### Added

- New resource `algizian_scope_catalog`: the plain-words descriptions of a tenant's own scopes (per language, with a default language and an `essential` flag) that the consent screen shows instead of the raw scope name. It owns the whole catalog; destroying it empties the catalog. Import with the tenant slug.
- `algizian_provider_credentials` accepts the providers `discord`, `github`, `twitch` and `linkedin` (client id and client secret); the `algizian_tenant.providers` description lists the opt-in providers.

### Changed

- The README documents installing a release without the Registry (download, verify the signature, local plugin folder) and the public signing key is published as `KEYS.asc`.

## 0.1.0 - 2026-11-27

First release.

- Resources: `algizian_tenant`, `algizian_custom_domain`, `algizian_client`, `algizian_provider_credentials`, `algizian_email_settings`, `algizian_service_account`, `algizian_service_account_token`.
- Data sources: `algizian_tenant`, `algizian_tenants` (filter by tags), `algizian_providers`.
- Tags on tenants, clients, service accounts and their tokens.
- `locked` on tenants: the API refuses to delete a locked tenant.
- Authentication with an organization token; the organization is read from the token.
- Distributed as a signed zip per platform on GitHub Releases (no Registry listing yet).
