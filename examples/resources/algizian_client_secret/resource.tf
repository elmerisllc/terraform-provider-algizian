# Rotate a client secret without downtime: add the new secret next to the old one,
# roll the new value out to your app, then remove the old secret (see the import example).
resource "algizian_client" "billing" {
  tenant        = algizian_tenant.staging.slug
  name          = "Billing service"
  type          = "confidential"
  redirect_uris = ["https://billing.example.com/callback"]
}

resource "algizian_client_secret" "billing_2027" {
  tenant    = algizian_tenant.staging.slug
  client_id = algizian_client.billing.id
  label     = "billing 2027"
}

output "billing_client_secret" {
  value     = algizian_client_secret.billing_2027.value
  sensitive = true
}
