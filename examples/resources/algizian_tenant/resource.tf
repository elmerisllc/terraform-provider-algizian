resource "algizian_tenant" "myapp" {
  name      = "MyApp"
  providers = ["google", "microsoft", "apple"]

  # Production tenants are locked: neither the API nor `terraform destroy` deletes them.
  # Set this to false and apply first to retire one. Temporary test tenants leave it off.
  locked = true

  # Scopes one authorization or token request may carry (default 100, at most 500).
  max_scopes_per_request = 100

  # Signing algorithms for the tokens of new clients, set separately: "RS256" (the default) or
  # "ES256". Left out, the value the tenant has is kept.
  id_token_signed_response_alg     = "ES256"
  access_token_signed_response_alg = "ES256"

  branding = {
    display_name  = "MyApp"
    primary_color = "#1f6feb"
    sign_in_title = "Sign in to MyApp"

    # The sign-in card colour, and links in the footer (https only).
    surface_color = "#ffffff"
    privacy_url   = "https://example.com/privacy"
    terms_url     = "https://example.com/terms"

    # Your own style rules (a safe list of selectors and properties; the API explains a refusal).
    custom_css = "button { border-radius: 6px; }"

    # Wording of single screens per language.
    texts = {
      "login.title"    = { en = "Sign in to MyApp", de = "Bei MyApp anmelden" }
      "login.subtitle" = { en = "Use your Google, Microsoft or Apple account" }
    }

    # A PNG, JPEG or WebP file; uploaded again when its content changes.
    logo_file = "${path.module}/logo.png"
  }

  tags = {
    product = "myapp"
    env     = "prod"
  }
}

# A temporary tenant for a test run: no lock, so `terraform destroy` removes it.
resource "algizian_tenant" "scratch" {
  name = "Scratch test"
  tags = { purpose = "ci" }
}
