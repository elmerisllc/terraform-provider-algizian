package provider_test

import (
	"fmt"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/elmerisllc/terraform-provider-algizian/internal/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// These tests run the provider through the real Terraform CLI against the in-memory fake (fake_test.go).
// They need `terraform` in PATH and TF_ACC=1.

var factories = map[string]func() (tfprotov6.ProviderServer, error){
	"algizian": providerserver.NewProtocol6WithError(provider.New("test")()),
}

func init() { provider.SetDomainPoll(10 * time.Millisecond) }

func cfg(f *fakeAPI, body string) string {
	return fmt.Sprintf(`
provider "algizian" {
  endpoint = "%s/api/v1"
  token    = "ag_test"
  org      = "acme"
}
%s`, f.srv.URL, body)
}

func TestTenantLifecycle(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy: func(*terraform.State) error {
			if len(f.tenants) != 0 {
				return fmt.Errorf("tenants left: %d", len(f.tenants))
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: cfg(f, `resource "algizian_tenant" "t" {
  name = "Acme"
  branding = { display_name = "Acme Games", primary_color = "#112233", sign_in_title = "Welcome" }
}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("algizian_tenant.t", "slug", regexp.MustCompile(`^t\d{6}$`)),
					resource.TestCheckResourceAttr("algizian_tenant.t", "org", "acme"),
					resource.TestCheckResourceAttr("algizian_tenant.t", "name", "Acme"),
					resource.TestCheckResourceAttr("algizian_tenant.t", "providers.#", "4"),
					resource.TestCheckResourceAttr("algizian_tenant.t", "branding.sign_in_title", "Welcome"),
					resource.TestMatchResourceAttr("algizian_tenant.t", "issuer", regexp.MustCompile(`^https://t\d{6}\.algizian\.test$`)),
				),
			},
			{ // a removed branding attribute is cleared with null, a changed one is patched, the providers shrink
				Config: cfg(f, `resource "algizian_tenant" "t" {
  name = "Acme"
  providers = ["google", "email"]
  branding = { display_name = "Acme Games", primary_color = "#445566" }
}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("algizian_tenant.t", "branding.primary_color", "#445566"),
					resource.TestCheckNoResourceAttr("algizian_tenant.t", "branding.sign_in_title"),
					resource.TestCheckResourceAttr("algizian_tenant.t", "providers.#", "2"),
					func(*terraform.State) error {
						for _, tn := range f.tenants {
							if _, has := tn["branding"].(map[string]any)["signInTitle"]; has {
								return fmt.Errorf("signInTitle was not cleared on the server")
							}
						}
						return nil
					},
				),
			},
			{ResourceName: "algizian_tenant.t", ImportState: true, ImportStateVerify: true},
		},
	})
}

func TestOrgTenantRefusesASlug(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config:      cfg(f, `resource "algizian_tenant" "t" { slug = "myapp-login" }`),
			ExpectError: regexp.MustCompile(`name is assigned`),
		}},
	})
}

func TestPlatformTenantWithSlug(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: fmt.Sprintf(`
provider "algizian" {
  endpoint = "%s/api/v1"
  token    = "ag_platform"
}
resource "algizian_tenant" "t" { slug = "acme-one" }`, f.srv.URL),
			Check: resource.TestCheckResourceAttr("algizian_tenant.t", "id", "acme-one"),
		}},
	})
}

func TestCustomDomainWaitsForActive(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: cfg(f, `
resource "algizian_tenant" "t" {}
resource "algizian_custom_domain" "d" {
  tenant          = algizian_tenant.t.slug
  hostname        = "login.example.com"
  wait_for_active = true
}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("algizian_custom_domain.d", "status", "active"),
					resource.TestCheckResourceAttr("algizian_custom_domain.d", "cname_target", "cname.algizian.test"),
					resource.TestCheckResourceAttr("algizian_custom_domain.d", "cname_name", "login.example.com"),
					resource.TestCheckResourceAttr("algizian_custom_domain.d", "issuer", "https://login.example.com"),
				),
			},
			{ // changing the hostname is an in-place update
				Config: cfg(f, `
resource "algizian_tenant" "t" {}
resource "algizian_custom_domain" "d" {
  tenant          = algizian_tenant.t.slug
  hostname        = "id.example.com"
  wait_for_active = true
}`),
				Check: resource.TestCheckResourceAttr("algizian_custom_domain.d", "issuer", "https://id.example.com"),
			},
		},
	})
}

func TestClientSecretIsKeptAndPublicHasNone(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: cfg(f, `
resource "algizian_tenant" "t" {}
resource "algizian_client" "web" {
  tenant        = algizian_tenant.t.slug
  name          = "Web"
  type          = "confidential"
  redirect_uris = ["https://app.example.com/cb"]
}
resource "algizian_client" "mobile" {
  tenant        = algizian_tenant.t.slug
  name          = "Mobile"
  redirect_uris = ["com.example.app:/cb"]
}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("algizian_client.mobile", "required_scopes.#", "0"),
					resource.TestMatchResourceAttr("algizian_client.web", "client_secret", regexp.MustCompile(`^cs_c_`)),
					resource.TestCheckNoResourceAttr("algizian_client.mobile", "client_secret"),
					resource.TestCheckResourceAttr("algizian_client.mobile", "type", "public"),
					resource.TestCheckResourceAttr("algizian_client.mobile", "first_party", "true"),
					resource.TestCheckResourceAttr("algizian_client.mobile", "grant_types.#", "2"),
				),
			},
			{ // an update keeps the secret
				Config: cfg(f, `
resource "algizian_tenant" "t" {}
resource "algizian_client" "web" {
  tenant        = algizian_tenant.t.slug
  name          = "Web app"
  type          = "confidential"
  redirect_uris = ["https://app.example.com/cb", "https://app.example.com/cb2"]
}
resource "algizian_client" "mobile" {
  tenant        = algizian_tenant.t.slug
  name            = "Mobile"
  redirect_uris   = ["com.example.app:/cb"]
  first_party     = false
  required_scopes = ["email"]
  metadata_claims = ["plan"]
}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("algizian_client.mobile", "required_scopes.#", "1"),
					resource.TestCheckResourceAttr("algizian_client.mobile", "metadata_claims.#", "1"),
					resource.TestCheckResourceAttr("algizian_client.web", "name", "Web app"),
					resource.TestCheckResourceAttr("algizian_client.web", "redirect_uris.#", "2"),
					resource.TestMatchResourceAttr("algizian_client.web", "client_secret", regexp.MustCompile(`^cs_c_`)),
				),
			},
		},
	})
}

func TestProviderCredentials(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: cfg(f, `
resource "algizian_tenant" "t" {}
resource "algizian_provider_credentials" "g" {
  tenant        = algizian_tenant.t.slug
  provider_name = "google"
  client_id     = "123-abc.apps.googleusercontent.com"
  client_secret = "s3cret"
}`),
				Check: resource.TestCheckResourceAttr("algizian_provider_credentials.g", "client_id", "123-abc.apps.googleusercontent.com"),
			},
		},
	})
}

func TestEmailSettings(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: cfg(f, `
resource "algizian_tenant" "t" {}
resource "algizian_email_settings" "e" {
  tenant    = algizian_tenant.t.slug
  sender    = "platform"
  template  = "graphic"
  daily_cap = 50
}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("algizian_email_settings.e", "from_address", "no-reply@algizian.test"),
					resource.TestCheckResourceAttr("algizian_email_settings.e", "ready", "true"),
					resource.TestCheckResourceAttr("algizian_email_settings.e", "daily_cap", "50"),
				),
			},
			{
				Config: cfg(f, `
resource "algizian_tenant" "t" {}
resource "algizian_email_settings" "e" {
  tenant       = algizian_tenant.t.slug
  sender       = "own"
  host         = "smtp.example.com"
  port         = 587
  security     = "starttls"
  username     = "mailer"
  password     = "pw"
  from_address = "login@example.com"
}`),
				Check: resource.TestCheckResourceAttr("algizian_email_settings.e", "host", "smtp.example.com"),
			},
		},
	})
}

func TestServiceAccountAndToken(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: cfg(f, `
resource "algizian_service_account" "ci" {
  name = "ci"
  role = "admin"
}
resource "algizian_service_account_token" "ci" {
  service_account_id = algizian_service_account.ci.id
  name               = "deploy"
}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("algizian_service_account.ci", "org", "acme"),
					resource.TestMatchResourceAttr("algizian_service_account_token.ci", "token", regexp.MustCompile(`^ag_secret_`)),
				),
			},
			{ // a role change is an in-place update; the token keeps working
				Config: cfg(f, `
resource "algizian_service_account" "ci" {
  name = "ci"
  role = "read"
}
resource "algizian_service_account_token" "ci" {
  service_account_id = algizian_service_account.ci.id
  name               = "deploy"
}`),
				Check: resource.TestCheckResourceAttr("algizian_service_account.ci", "role", "read"),
			},
			{ResourceName: "algizian_service_account.ci", ImportState: true, ImportStateIdFunc: func(s *terraform.State) (string, error) {
				return "acme/" + s.RootModule().Resources["algizian_service_account.ci"].Primary.ID, nil
			}, ImportStateVerify: true},
		},
	})
}

func TestDataSources(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: cfg(f, `
resource "algizian_tenant" "t" {}
data "algizian_tenant" "t" { slug = algizian_tenant.t.slug }
data "algizian_providers" "all" {}`),
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestMatchResourceAttr("data.algizian_tenant.t", "issuer", regexp.MustCompile(`^https://t\d{6}\.algizian\.test$`)),
				resource.TestCheckResourceAttr("data.algizian_providers.all", "providers.0.provider_name", "google"),
			),
		}},
	})
}

func TestMissingTokenIsReported(t *testing.T) {
	t.Setenv("ALGIZIAN_TOKEN", "")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: `provider "algizian" {}
data "algizian_providers" "all" {}`,
			ExpectError: regexp.MustCompile(`Missing API token`),
		}},
	})
}

func TestAppleCredentialsNeedKeyMaterial(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: cfg(f, `resource "algizian_provider_credentials" "a" {
  tenant        = "acme"
  provider_name = "apple"
  client_id     = "com.example.signin"
  team_id       = "TEAM123456"
}`),
			ExpectError: regexp.MustCompile(`(?s)key_id.*is required`),
		}},
	})
}

func TestEmailPortMustBeATlsPort(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config: cfg(f, `resource "algizian_email_settings" "e" {
  tenant = "acme"
  sender = "own"
  port   = 25
}`),
			ExpectError: regexp.MustCompile(`465`),
		}},
	})
}

// A token that belongs to an organization is enough: the org comes from GET /me. Tags are set, replaced, cleared and filtered.
func TestTagsAndTenantListWithOrgFromToken(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	noOrg := func(body string) string {
		return fmt.Sprintf("provider \"algizian\" {\n  endpoint = \"%s/api/v1\"\n  token    = \"ag_test\"\n}\n%s", f.srv.URL, body)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: noOrg(`
resource "algizian_tenant" "myapp" {
  name = "MyApp"
  tags = { product = "myapp", env = "prod" }
}
resource "algizian_tenant" "other" {
  name = "Other"
  tags = { product = "other" }
}
resource "algizian_client" "web" {
  tenant        = algizian_tenant.myapp.slug
  name          = "Web"
  redirect_uris = ["https://app.example.com/cb"]
  tags          = { app = "web" }
}
resource "algizian_service_account" "ci" {
  name = "ci"
  role = "read"
  tags = { system = "ci" }
}
resource "algizian_service_account_token" "ci" {
  service_account_id = algizian_service_account.ci.id
  name               = "k"
  tags               = { purpose = "deploy" }
}
data "algizian_tenants" "myapp" {
  tags       = { product = "myapp" }
  depends_on = [algizian_tenant.myapp, algizian_tenant.other]
}
data "algizian_tenants" "all" {
  depends_on = [algizian_tenant.myapp, algizian_tenant.other]
}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("algizian_tenant.myapp", "org", "acme"),
					resource.TestCheckResourceAttr("algizian_tenant.myapp", "tags.product", "myapp"),
					resource.TestCheckResourceAttr("algizian_client.web", "tags.app", "web"),
					resource.TestCheckResourceAttr("algizian_service_account.ci", "tags.system", "ci"),
					resource.TestCheckResourceAttr("algizian_service_account_token.ci", "tags.purpose", "deploy"),
					resource.TestCheckResourceAttr("data.algizian_tenants.myapp", "tenants.#", "1"),
					resource.TestCheckResourceAttr("data.algizian_tenants.myapp", "tenants.0.name", "MyApp"),
					resource.TestCheckResourceAttr("data.algizian_tenants.all", "tenants.#", "2"),
				),
			},
			{ // replace, then clear
				Config: noOrg(`
resource "algizian_tenant" "myapp" {
  name = "MyApp"
  tags = { env = "staging" }
}
resource "algizian_tenant" "other" {
  name = "Other"
  tags = {}
}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("algizian_tenant.myapp", "tags.%", "1"),
					resource.TestCheckResourceAttr("algizian_tenant.myapp", "tags.env", "staging"),
					resource.TestCheckResourceAttr("algizian_tenant.other", "tags.%", "0"),
				),
			},
		},
	})
}

func TestRefusedTokenIsReported(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{{
			Config:      fmt.Sprintf("provider \"algizian\" {\n  endpoint = \"%s/api/v1\"\n  token    = \"wrong\"\n}\ndata \"algizian_providers\" \"all\" {}", f.srv.URL),
			ExpectError: regexp.MustCompile(`token was refused`),
		}},
	})
}

func TestTenantLock(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	locked := func(v string) string {
		return cfg(f, fmt.Sprintf(`resource "algizian_tenant" "t" {
  locked = %s
}`, v))
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: locked("true"), Check: resource.TestCheckResourceAttr("algizian_tenant.t", "locked", "true")},
			{Config: locked("true"), Destroy: true, ExpectError: regexp.MustCompile(`(?s)tenant is locked.*locked = false`)},
			{Config: locked("false"), Check: resource.TestCheckResourceAttr("algizian_tenant.t", "locked", "false")},
		},
	})
}

func TestTenantMaxScopesPerRequest(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	cfgN := func(body string) string { return cfg(f, `resource "algizian_tenant" "t" {`+body+`}`) }
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: cfgN(``), Check: resource.TestCheckResourceAttr("algizian_tenant.t", "max_scopes_per_request", "100")},
			{Config: cfgN(`max_scopes_per_request = 300`), Check: resource.TestCheckResourceAttr("algizian_tenant.t", "max_scopes_per_request", "300")},
			{Config: cfgN(`max_scopes_per_request = 50`), Check: resource.TestCheckResourceAttr("algizian_tenant.t", "max_scopes_per_request", "50")},
		},
	})
}

func TestTenantIsUnlockedByDefault(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: cfg(f, `resource "algizian_tenant" "t" {}`), Check: resource.TestCheckResourceAttr("algizian_tenant.t", "locked", "false")},
		},
	})
}

func TestScopeCatalog(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: cfg(f, `
resource "algizian_tenant" "t" {}
resource "algizian_scope_catalog" "c" {
  tenant           = algizian_tenant.t.slug
  default_language = "en"
  scopes = {
    "invoices:read"   = { description = { en = "See your invoices" } }
    "invoices:manage" = { description = { en = "Change invoice due dates", "de-at" = "Faelligkeiten aendern" }, essential = true }
  }
}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("algizian_scope_catalog.c", "scopes.invoices:read.essential", "false"),
					resource.TestCheckResourceAttr("algizian_scope_catalog.c", "scopes.invoices:manage.essential", "true"),
					resource.TestCheckResourceAttr("algizian_scope_catalog.c", "scopes.invoices:manage.description.de-at", "Faelligkeiten aendern"),
				),
			},
			{
				// the next plan is empty although the API spells the tag de-AT
				Config: cfg(f, `
resource "algizian_tenant" "t" {}
resource "algizian_scope_catalog" "c" {
  tenant           = algizian_tenant.t.slug
  default_language = "en"
  scopes = {
    "invoices:read" = { description = { en = "See your invoices" } }
    "invoices:manage" = { description = { en = "Change invoice due dates", "de-at" = "Faelligkeiten aendern" }, essential = true }
  }
}`),
				PlanOnly: true,
			},
			{
				Config: cfg(f, `
resource "algizian_tenant" "t" {}
resource "algizian_scope_catalog" "c" {
  tenant = algizian_tenant.t.slug
  scopes = { "files:read" = { description = { fr = "Voir les fichiers" } } }
}`),
				Check: resource.TestCheckResourceAttr("algizian_scope_catalog.c", "scopes.%", "1"),
			},
		},
	})
}

func TestClientPostLogoutRedirectUris(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: cfg(f, `
resource "algizian_tenant" "t" {}
resource "algizian_client" "web" {
  tenant                    = algizian_tenant.t.slug
  name                      = "Web"
  redirect_uris             = ["https://app.example.com/cb"]
  post_logout_redirect_uris = ["https://app.example.com/signed-out"]
}
resource "algizian_client" "plain" {
  tenant        = algizian_tenant.t.slug
  name          = "Plain"
  redirect_uris = ["https://plain.example.com/cb"]
}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("algizian_client.web", "post_logout_redirect_uris.0", "https://app.example.com/signed-out"),
					resource.TestCheckResourceAttr("algizian_client.plain", "post_logout_redirect_uris.#", "0"),
				),
			},
			{
				Config: cfg(f, `
resource "algizian_tenant" "t" {}
resource "algizian_client" "web" {
  tenant                    = algizian_tenant.t.slug
  name                      = "Web"
  redirect_uris             = ["https://app.example.com/cb"]
  post_logout_redirect_uris = ["https://app.example.com/signed-out", "https://app.example.com/bye"]
}
resource "algizian_client" "plain" {
  tenant        = algizian_tenant.t.slug
  name          = "Plain"
  redirect_uris = ["https://plain.example.com/cb"]
}`),
				Check: resource.TestCheckResourceAttr("algizian_client.web", "post_logout_redirect_uris.#", "2"),
			},
		},
	})
}

func TestBrandingNewFieldsTextsAndLogo(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	dir := t.TempDir()
	logo := dir + "/logo.png"
	if err := os.WriteFile(logo, []byte("\x89PNG fake one"), 0o600); err != nil {
		t.Fatal(err)
	}
	conf := func(extra string) string {
		return cfg(f, `resource "algizian_tenant" "t" {
  branding = {
    display_name  = "Acme"
    surface_color = "#ffffff"
    privacy_url   = "https://example.com/privacy"
    terms_url     = "https://example.com/terms"
    custom_css    = "button { border-radius: 4px; }"
`+extra+`
  }
}`)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: conf(`    texts = { "login.title" = { en = "Hello", de = "Hallo" } }
    logo_file = "` + logo + `"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("algizian_tenant.t", "branding.surface_color", "#ffffff"),
					resource.TestCheckResourceAttr("algizian_tenant.t", "branding.privacy_url", "https://example.com/privacy"),
					resource.TestCheckResourceAttr("algizian_tenant.t", "branding.terms_url", "https://example.com/terms"),
					resource.TestCheckResourceAttr("algizian_tenant.t", "branding.custom_css", "button { border-radius: 4px; }"),
					resource.TestCheckResourceAttr("algizian_tenant.t", "branding.texts.login.title.de", "Hallo"),
					resource.TestMatchResourceAttr("algizian_tenant.t", "logo_sha256", regexp.MustCompile(`^[0-9a-f]{64}$`)),
					func(*terraform.State) error {
						if f.logoPuts != 1 {
							return fmt.Errorf("logo uploads: %d, want 1", f.logoPuts)
						}
						return nil
					},
				),
			},
			{ // texts change, same logo: no new upload
				Config: conf(`    texts = { "login.title" = { en = "Welcome" } }
    logo_file = "` + logo + `"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("algizian_tenant.t", "branding.texts.login.title.en", "Welcome"),
					resource.TestCheckNoResourceAttr("algizian_tenant.t", "branding.texts.login.title.de"),
					func(*terraform.State) error {
						if f.logoPuts != 1 {
							return fmt.Errorf("logo uploads: %d, want 1", f.logoPuts)
						}
						return nil
					},
				),
			},
			{ // a changed file is uploaded again
				PreConfig: func() { _ = os.WriteFile(logo, []byte("\x89PNG fake two"), 0o600) },
				Config:    conf(`    logo_file = "` + logo + `"`),
				Check: func(*terraform.State) error {
					if f.logoPuts != 2 {
						return fmt.Errorf("logo uploads: %d, want 2", f.logoPuts)
					}
					return nil
				},
			},
			{ // removing logo_file removes the logo and texts are cleared
				Config: conf(``),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("algizian_tenant.t", "logo_sha256"),
					resource.TestCheckNoResourceAttr("algizian_tenant.t", "branding.texts.login.title.en"),
					func(*terraform.State) error {
						if len(f.logos) != 0 {
							return fmt.Errorf("logo still stored")
						}
						return nil
					},
				),
			},
		},
	})
}

func TestTestUserAndLoginToken(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		CheckDestroy: func(*terraform.State) error {
			if len(f.testUsers) != 0 || len(f.ttokens) != 0 {
				return fmt.Errorf("left over: %d users, %d tokens", len(f.testUsers), len(f.ttokens))
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: cfg(f, `
resource "algizian_tenant" "t" {
  providers = ["google", "test"]
}
resource "algizian_test_user" "ci" {
  tenant  = algizian_tenant.t.slug
  email   = "ci@example.com"
  name    = "CI user"
  user_id = "test_ci"
}
resource "algizian_test_user" "auto" {
  tenant = algizian_tenant.t.slug
  email  = "auto@example.com"
}
resource "algizian_test_login_token" "ci" {
  tenant = algizian_tenant.t.slug
  name   = "ci pipeline"
}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("algizian_test_user.ci", "id", "test_ci"),
					resource.TestMatchResourceAttr("algizian_test_user.auto", "id", regexp.MustCompile(`^test_`)),
					resource.TestMatchResourceAttr("algizian_test_login_token.ci", "token", regexp.MustCompile(`^ag_secret_tk_`)),
					resource.TestCheckResourceAttrSet("algizian_test_login_token.ci", "prefix"),
				),
			},
			{ResourceName: "algizian_test_user.ci", ImportState: true, ImportStateIdFunc: func(s *terraform.State) (string, error) {
				return s.RootModule().Resources["algizian_tenant.t"].Primary.ID + "/test_ci", nil
			}, ImportStateVerify: true},
		},
	})
}

func TestTenantSigningAlgIsKeptWhenNotConfigured(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	cfgAlg := func(extra string) string {
		return cfg(f, `
resource "algizian_tenant" "t" {
`+extra+`
}`)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: cfgAlg(``), Check: resource.TestCheckResourceAttr("algizian_tenant.t", "id_token_signed_response_alg", "RS256")},
			{Config: cfgAlg(`id_token_signed_response_alg = "ES256"`), Check: resource.TestCheckResourceAttr("algizian_tenant.t", "id_token_signed_response_alg", "ES256")},
			// the attribute is removed again: the server value stays and no change is planned
			{Config: cfgAlg(`id_token_signed_response_alg = "es256"`), ExpectError: regexp.MustCompile(`(?s)RS256.*ES256`)},
			{Config: cfgAlg(``), PlanOnly: true},
			{Config: cfgAlg(``), Check: resource.TestCheckResourceAttr("algizian_tenant.t", "id_token_signed_response_alg", "ES256")},
		},
	})
}

func TestAccessTokenSigningAlgIsSeparateAndKept(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	cfgA := func(tenantExtra, clientExtra string) string {
		return cfg(f, `
resource "algizian_tenant" "t" {
`+tenantExtra+`
}
resource "algizian_client" "app" {
  tenant        = algizian_tenant.t.slug
  name          = "App"
  redirect_uris = ["https://app.example.com/cb"]
`+clientExtra+`
}`)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			// RS256 for both tokens when nothing is set
			{Config: cfgA(``, ``), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("algizian_tenant.t", "access_token_signed_response_alg", "RS256"),
				resource.TestCheckResourceAttr("algizian_client.app", "id_token_signed_response_alg", "RS256"),
				resource.TestCheckResourceAttr("algizian_client.app", "access_token_signed_response_alg", "RS256"),
			)},
			// the two are separate: ES256 for the access token only, ML-DSA for the ID token of one client
			{Config: cfgA(`access_token_signed_response_alg = "ES256"`, `id_token_signed_response_alg = "ML-DSA-65"
  access_token_signed_response_alg = "ML-DSA-65"`), Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr("algizian_tenant.t", "access_token_signed_response_alg", "ES256"),
				resource.TestCheckResourceAttr("algizian_tenant.t", "id_token_signed_response_alg", "RS256"),
				resource.TestCheckResourceAttr("algizian_client.app", "id_token_signed_response_alg", "ML-DSA-65"),
				resource.TestCheckResourceAttr("algizian_client.app", "access_token_signed_response_alg", "ML-DSA-65"),
			)},
			// the tenant takes RS256 or ES256 only, and the spelling is exact
			{Config: cfgA(`access_token_signed_response_alg = "ML-DSA-65"`, ``), ExpectError: regexp.MustCompile(`access_token_signed_response_alg`)},
			{Config: cfgA(``, `access_token_signed_response_alg = "es256"`), ExpectError: regexp.MustCompile(`access_token_signed_response_alg`)},
			// left out again: the stored values stay, no change is planned
			{Config: cfgA(``, `id_token_signed_response_alg = "ML-DSA-65"`), PlanOnly: true},
		},
	})
}

func TestClientLoginPromptAndSigningAlg(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	cfgC := func(extra string) string {
		return cfg(f, `
resource "algizian_tenant" "t" {
  id_token_signed_response_alg = "ES256"
}
resource "algizian_client" "app" {
  tenant        = algizian_tenant.t.slug
  name          = "App"
  redirect_uris = ["https://app.example.com/cb"]
`+extra+`
}
resource "algizian_client" "plain" {
  tenant        = algizian_tenant.t.slug
  name          = "Plain"
  redirect_uris = ["https://plain.example.com/cb"]
}`)
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: cfgC(``),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("algizian_client.app", "login_prompt", "default"),
					resource.TestCheckResourceAttr("algizian_client.app", "id_token_signed_response_alg", "ES256"), // inherited from the tenant
				),
			},
			{
				Config: cfgC(`login_prompt = "always"
  identity_claims = "id_token"
  id_token_signed_response_alg = "RS256"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("algizian_client.app", "identity_claims", "id_token"),
					resource.TestCheckResourceAttr("algizian_client.plain", "identity_claims", "off"),
					resource.TestCheckResourceAttr("algizian_client.app", "login_prompt", "always"),
					resource.TestCheckResourceAttr("algizian_client.app", "id_token_signed_response_alg", "RS256"),
					resource.TestCheckResourceAttr("algizian_client.plain", "login_prompt", "default"),
				),
			},
			{Config: cfgC(`identity_claims = "everything"`), ExpectError: regexp.MustCompile(`identity_claims`)},
			{Config: cfgC(`login_prompt = "sometimes"`), ExpectError: regexp.MustCompile(`login_prompt`)},
			{Config: cfgC(`id_token_signed_response_alg = "HS256"`), ExpectError: regexp.MustCompile(`id_token_signed_response_alg`)},
			{Config: cfgC(`login_prompt = "always"
  identity_claims = "id_token"
  id_token_signed_response_alg = "RS256"`), PlanOnly: true},
			{Config: cfgC(`identity_claims = "everything"`), ExpectError: regexp.MustCompile(`identity_claims`)},
			{Config: cfgC(`login_prompt = "sometimes"`), ExpectError: regexp.MustCompile(`login_prompt`)},
			{Config: cfgC(`id_token_signed_response_alg = "HS256"`), ExpectError: regexp.MustCompile(`id_token_signed_response_alg`)},
			{Config: cfgC(`login_prompt = "always"
  identity_claims = "id_token"
  id_token_signed_response_alg = "RS256"`), PlanOnly: true},
			{
				Config: cfgC(`access_token_format = "opaque"`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("algizian_client.app", "access_token_format", "opaque"),
					resource.TestCheckResourceAttr("algizian_client.plain", "access_token_format", "jwt"),
				),
			},
			{Config: cfgC(`access_token_format = "reference"`), ExpectError: regexp.MustCompile(`access_token_format`)},
			{Config: cfgC(`access_token_format = "opaque"`), PlanOnly: true},
		},
	})
}

func TestClientSecretRotationAndNoDrift(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	const base = `
resource "algizian_tenant" "t" {}
resource "algizian_client" "web" {
  tenant        = algizian_tenant.t.slug
  name          = "Web"
  type          = "confidential"
  redirect_uris = ["https://app.example.com/cb"]
}`
	secrets := func() []map[string]any {
		for k, v := range f.secrets {
			_ = k
			return v
		}
		return nil
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{ // the client alone: one secret, made with the client
				Config: cfg(f, base),
				Check: func(*terraform.State) error {
					if n := len(secrets()); n != 1 {
						return fmt.Errorf("secrets: %d", n)
					}
					return nil
				},
			},
			{ // a second secret through the resource (rotation)
				Config: cfg(f, base+`
resource "algizian_client_secret" "next" {
  tenant     = algizian_tenant.t.slug
  client_id  = algizian_client.web.id
  label      = "billing v2"
  expires_at = "2031-01-01T00:00:00Z"
}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestMatchResourceAttr("algizian_client_secret.next", "value", regexp.MustCompile(`^cs_value_sec_`)),
					resource.TestCheckResourceAttr("algizian_client_secret.next", "label", "billing v2"),
					resource.TestCheckResourceAttr("algizian_client_secret.next", "status", "active"),
					resource.TestCheckResourceAttr("algizian_client_secret.next", "last4", "wxyz"),
					func(*terraform.State) error {
						if n := len(secrets()); n != 2 {
							return fmt.Errorf("secrets: %d", n)
						}
						return nil
					},
				),
			},
			{ // an apply of the client with a secret made elsewhere: no difference, nothing deleted
				PreConfig: func() {
					for k := range f.secrets {
						f.secrets[k][0]["status"] = "disabled" // switched off through the API: reported, not a difference
					}
				},
				Config: cfg(f, base+`
resource "algizian_client_secret" "next" {
  tenant     = algizian_tenant.t.slug
  client_id  = algizian_client.web.id
  label      = "billing v2"
  expires_at = "2031-01-01T00:00:00.000Z"
}`),
				ExpectNonEmptyPlan: false,
			},
			{ResourceName: "algizian_client_secret.next", ImportState: true, ImportStateVerify: true, ImportStateVerifyIgnore: []string{"value", "expires_at"},
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					r := s.RootModule().Resources["algizian_client_secret.next"].Primary
					return r.Attributes["tenant"] + "/" + r.Attributes["client_id"] + "/" + r.ID, nil
				}},
		},
	})
}

func TestClientSecretNeverTouchedByClientResource(t *testing.T) {
	f := newFake()
	defer f.srv.Close()
	cfgText := cfg(f, `
resource "algizian_tenant" "t" {}
resource "algizian_client" "web" {
  tenant        = algizian_tenant.t.slug
  name          = "Web"
  type          = "confidential"
  redirect_uris = ["https://app.example.com/cb"]
}`)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{Config: cfgText},
			{ // a secret added through the API or the MCP, and the client name changed: apply keeps every secret, plan afterwards is empty
				PreConfig: func() {
					for k := range f.secrets {
						f.secrets[k] = append(f.secrets[k], map[string]any{"id": "sec_elsewhere", "status": "active", "last4": "abcd", "createdAt": "2026-12-16T00:00:00.000Z"})
					}
				},
				Config: cfg(f, `
resource "algizian_tenant" "t" {}
resource "algizian_client" "web" {
  tenant        = algizian_tenant.t.slug
  name          = "Web renamed"
  type          = "confidential"
  redirect_uris = ["https://app.example.com/cb"]
}`),
				Check: func(*terraform.State) error {
					for _, v := range f.secrets {
						if len(v) != 2 || v[1]["id"] != "sec_elsewhere" {
							return fmt.Errorf("secrets were changed: %v", v)
						}
					}
					return nil
				},
			},
			{Config: cfg(f, `
resource "algizian_tenant" "t" {}
resource "algizian_client" "web" {
  tenant        = algizian_tenant.t.slug
  name          = "Web renamed"
  type          = "confidential"
  redirect_uris = ["https://app.example.com/cb"]
}`), PlanOnly: true},
		},
	})
}
