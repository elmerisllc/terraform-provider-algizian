# Plain-words descriptions the consent screen shows instead of the raw scope names.
resource "algizian_scope_catalog" "myapp" {
  tenant           = algizian_tenant.myapp.slug
  default_language = "en"

  scopes = {
    "invoices:read" = {
      description = { en = "See your invoices" }
    }
    "invoices:manage" = {
      description = {
        en = "Modify an invoice's due date, or recall the invoice"
        de = "Fälligkeitsdatum einer Rechnung ändern oder die Rechnung zurückrufen"
      }
      essential = true
    }
  }
}
