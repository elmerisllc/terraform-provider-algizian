# The tenant must offer the `test` provider.
resource "algizian_tenant" "staging" {
  name      = "MyApp staging"
  providers = ["google", "test"]
}

resource "algizian_test_user" "ci" {
  tenant  = algizian_tenant.staging.slug
  email   = "ci@example.com"
  name    = "CI user"
  user_id = "test_ci" # optional: test_ followed by letters, digits, - or _
}
