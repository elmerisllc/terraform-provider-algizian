resource "algizian_client" "web" {
  tenant        = algizian_tenant.myapp.slug
  name          = "MyApp web"
  type          = "confidential"
  redirect_uris = ["https://app.example.com/auth/callback"]
  tags          = { app = "web" }

  # Where the end-session endpoint may send the person back to after sign-out.
  post_logout_redirect_uris = ["https://app.example.com/signed-out"]

  # Signing algorithms of this client's ID token and access token, set separately ("RS256", the
  # default, "ES256", or the opt-in post-quantum "ML-DSA-44", "ML-DSA-65", "ML-DSA-87"). Left out,
  # a new client takes the tenant's value and keeps it.
  id_token_signed_response_alg     = "ES256"
  access_token_signed_response_alg = "ES256"
}

resource "algizian_client" "mobile" {
  tenant        = algizian_tenant.myapp.slug
  name          = "MyApp mobile"
  redirect_uris = ["com.example.myapp:/oauth2redirect"]

  # Show the sign-in screen on every request, as if prompt=login were sent. For apps whose
  # sign-out cannot end the browser session, so the next person is not signed in automatically.
  login_prompt = "always"
}

# A third-party style client: people see the consent screen with a switch per scope,
# and the scopes listed here cannot be switched off.
resource "algizian_client" "partner" {
  tenant          = algizian_tenant.myapp.slug
  name            = "Partner app"
  redirect_uris   = ["https://partner.example.com/callback"]
  first_party     = false
  required_scopes = ["invoices:read"]
  metadata_claims = ["plan"]
}

output "web_client_id" {
  value = algizian_client.web.id
}

output "web_client_secret" {
  value     = algizian_client.web.client_secret
  sensitive = true
}
