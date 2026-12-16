resource "algizian_client" "web" {
  tenant        = algizian_tenant.myapp.slug
  name          = "MyApp web"
  type          = "confidential"
  redirect_uris = ["https://app.example.com/auth/callback"]
  tags          = { app = "web" }

  # Where the end-session endpoint may send the person back to after sign-out.
  post_logout_redirect_uris = ["https://app.example.com/signed-out"]
}

resource "algizian_client" "mobile" {
  tenant        = algizian_tenant.myapp.slug
  name          = "MyApp mobile"
  redirect_uris = ["com.example.myapp:/oauth2redirect"]
}

# A third-party style client: people see the consent screen with a switch per scope,
# and the scopes listed here cannot be switched off.
resource "algizian_client" "partner" {
  tenant          = algizian_tenant.myapp.slug
  name            = "Partner app"
  redirect_uris   = ["https://partner.example.com/callback"]
  first_party     = false
  required_scopes = ["invoices:read"]
}

output "web_client_id" {
  value = algizian_client.web.id
}

output "web_client_secret" {
  value     = algizian_client.web.client_secret
  sensitive = true
}
