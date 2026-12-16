# The narrow credential your tests use to ask for a one-time login link of a test user.
resource "algizian_test_login_token" "ci" {
  tenant = algizian_tenant.staging.slug
  name   = "ci pipeline"
}

output "test_login_token" {
  value     = algizian_test_login_token.ci.token
  sensitive = true
}
