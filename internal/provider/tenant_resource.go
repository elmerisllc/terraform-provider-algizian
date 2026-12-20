package provider

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/elmerisllc/terraform-provider-algizian/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = (*tenantResource)(nil)
	_ resource.ResourceWithConfigure   = (*tenantResource)(nil)
	_ resource.ResourceWithImportState = (*tenantResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*tenantResource)(nil)
)

func NewTenantResource() resource.Resource { return &tenantResource{} }

// defaultMaxScopes is the server default for limits.maxScopesPerRequest.
const defaultMaxScopes int64 = 100

type tenantResource struct{ d *Data }

type tenantModel struct {
	ID         types.String `tfsdk:"id"`
	Slug       types.String `tfsdk:"slug"`
	Name       types.String `tfsdk:"name"`
	Org        types.String `tfsdk:"org"`
	Providers  types.Set    `tfsdk:"providers"`
	Branding   types.Object `tfsdk:"branding"`
	Tags       types.Map    `tfsdk:"tags"`
	Locked     types.Bool   `tfsdk:"locked"`
	MaxScopes  types.Int64  `tfsdk:"max_scopes_per_request"`
	SigningAlg types.String `tfsdk:"id_token_signed_response_alg"`
	AccessAlg  types.String `tfsdk:"access_token_signed_response_alg"`
	LogoSHA    types.String `tfsdk:"logo_sha256"`
	Issuer     types.String `tfsdk:"issuer"`
	CreatedAt  types.String `tfsdk:"created_at"`
}

// brandingKeys maps the Terraform attribute to the API field.
var brandingKeys = []struct{ tf, api string }{
	{"display_name", "displayName"},
	{"primary_color", "primaryColor"},
	{"background_color", "backgroundColor"},
	{"text_color", "textColor"},
	{"surface_color", "surfaceColor"},
	{"privacy_url", "privacyUrl"},
	{"terms_url", "termsUrl"},
	{"sign_in_title", "signInTitle"},
	{"sign_in_subtitle", "signInSubtitle"},
	{"consent_note", "consentNote"},
	{"footer_text", "footerText"},
	{"shared_app_notice", "sharedAppNotice"},
	{"custom_css", "customCss"},
}

// textsType is the type of branding.texts: screen text key -> language tag -> text.
var textsType = types.MapType{ElemType: types.MapType{ElemType: types.StringType}}

func brandingAttrTypes() map[string]attr.Type {
	m := map[string]attr.Type{}
	for _, k := range brandingKeys {
		m[k.tf] = types.StringType
	}
	m["texts"] = textsType
	m["logo_file"] = types.StringType
	return m
}

func (r *tenantResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_tenant"
}

func (r *tenantResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	brand := map[string]schema.Attribute{}
	desc := map[string]string{
		"display_name":      "Name shown on the sign-in page and in consent screens (1 to 80 characters).",
		"primary_color":     "Button colour, `#rrggbb`.",
		"background_color":  "Page background, `#rrggbb`.",
		"text_color":        "Text colour, `#rrggbb`.",
		"sign_in_title":     "Heading of the sign-in page (up to 80 characters).",
		"sign_in_subtitle":  "Text under the heading (up to 200 characters).",
		"consent_note":      "Note on the consent screen (up to 300 characters).",
		"footer_text":       "Footer line (up to 200 characters).",
		"shared_app_notice": "Notice shown while the shared provider app is used (up to 300 characters).",
		"surface_color":     "Colour of the sign-in card, `#rrggbb`, the same in light and dark mode. With it set, a `text_color` that has less than 4.5:1 contrast on it is refused by the API. _Added in 0.5.0._",
		"privacy_url":       "Link to your privacy policy in the sign-in footer: `https`, up to 500 characters. _Added in 0.5.0._",
		"terms_url":         "Link to your terms in the sign-in footer: `https`, up to 500 characters. _Added in 0.5.0._",
		"custom_css":        "Your own style rules for the sign-in pages (up to 4000 characters). Only a safe list of selectors and properties is accepted; the API refuses the whole text with an error that says why, and stores the cleaned-up form. _Added in 0.5.0._",
	}
	for _, k := range brandingKeys {
		brand[k.tf] = schema.StringAttribute{Optional: true, Description: desc[k.tf]}
	}
	brand["texts"] = schema.MapAttribute{
		Optional: true, ElementType: types.MapType{ElemType: types.StringType},
		Description: "Wording of single sign-in screens per language: a map from the screen text (`login.title`, `login.subtitle`, `consent.title`, `consent.note`, `email.title`, `email.subtitle`, `code.title`, `code.subtitle`, `link.title`, `link.subtitle`) to a map from a language tag (`en`, `de`, `pt-BR`) to the text (up to 200 characters, plain text; `{client}` and `{name}` are replaced by the app name and the tenant's display name). The visitor's language decides, then English. The map replaces all texts as a whole. _Added in 0.5.0._",
	}
	brand["logo_file"] = schema.StringAttribute{
		Optional:    true,
		Description: "Path of a PNG, JPEG or WebP file (at most 1 MB, shorter side at least 128 pixels) uploaded as the tenant logo; it is cropped to a square and stored at 128 x 128 pixels. The file is uploaded again when its content changes; removing the attribute removes the logo. The API returns no file path, so a logo set outside Terraform is not detected. _Added in 0.5.0._",
	}
	resp.Schema = schema.Schema{
		Description: "A tenant: one sign-in domain with its own users, OIDC clients, providers and branding. " +
			"With an organization (`org` or the provider default) the name `<slug>.algizian.com` is assigned and returned in `slug`; " +
			"only a platform token may choose a slug. Deleting a tenant needs a platform token or an organization admin token; set `locked = true` to protect it. " +
			"The logo is set with `branding.logo_file`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The slug.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"slug": schema.StringAttribute{
				Optional: true, Computed: true,
				Description:   "The tenant name in `<slug>.algizian.com` (4 to 40 characters). Assigned when the tenant is created under an organization; set it only with a platform token. Cannot be changed.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace(), stringplanmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				Optional: true, Computed: true,
				Description:   "Display name of the tenant (1 to 80 characters). Defaults to the branding display name, else the slug.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"org": schema.StringAttribute{
				Optional: true, Computed: true,
				Description:   "Organization slug. Defaults to the provider `org`. A tenant cannot move between organizations.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIfConfigured(), stringplanmodifier.UseStateForUnknown()},
			},
			"providers": schema.SetAttribute{
				Optional: true, Computed: true, ElementType: types.StringType,
				Description:   "Sign-in providers offered: `google`, `microsoft`, `apple`, `discord`, `github`, `twitch`, `linkedin`, `steam`, `email`. Default: google, microsoft and apple; the others are opt-in. See the `algizian_providers` data source.",
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
			},
			"branding": schema.SingleNestedAttribute{
				Optional:    true,
				Description: "Sign-in page branding. An attribute removed from the configuration is cleared.",
				Attributes:  brand,
			},
			"max_scopes_per_request": schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(defaultMaxScopes), Description: "Scopes one authorization or token request may carry; a request over the limit fails with `invalid_scope`. Default `100`, at most `500` (a higher limit is set by Algizian support). The whole `scope` parameter is also capped at 16384 characters. _Added in 0.4.0._"},
			"id_token_signed_response_alg": schema.StringAttribute{
				Optional: true, Computed: true,
				Description:   "Signing algorithm of the ID tokens for new clients of this tenant: exactly `RS256` (the default for everything) or `ES256` (case-sensitive; the access token has its own `access_token_signed_response_alg`). Left out, the value the tenant has is read and kept (no change is planned). A client created without its own value takes this one and keeps it; existing clients are not changed. _Added in 0.6.0._",
				Validators:    []validator.String{stringvalidator.OneOf("RS256", "ES256")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"access_token_signed_response_alg": schema.StringAttribute{
				Optional: true, Computed: true,
				Description:   "Signing algorithm of the access tokens (`at+jwt`) for new clients of this tenant, chosen separately from `id_token_signed_response_alg`: exactly `RS256` (the default for everything) or `ES256` (case-sensitive; the post-quantum values are a per-client opt-in only). Left out, the value the tenant has is read and kept (no change is planned). A client created without its own value takes this one and keeps it; existing clients are not changed. _Added in 0.7.0._",
				Validators:    []validator.String{stringvalidator.OneOf("RS256", "ES256")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"logo_sha256": schema.StringAttribute{Computed: true, Description: "SHA-256 of the `branding.logo_file` content that was last uploaded; changes when the file changes. _Added in 0.5.0._"},
			"locked":      schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false), Description: "Deletion lock. While `true` the API refuses to delete the tenant (and so does `terraform destroy`); set it to `false` and apply before destroying. Leave it off for temporary test tenants. Default `false`."},
			"tags":        schema.MapAttribute{Optional: true, Computed: true, ElementType: types.StringType, Description: tagsSchemaDescription, PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()}},
			"issuer":      schema.StringAttribute{Computed: true, Description: "The default issuer `https://<slug>.algizian.com`. With an active custom domain the issuer is the custom host, see `algizian_custom_domain`.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"created_at":  schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		},
	}
}

func (r *tenantResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.d = configure(req.ProviderData, &resp.Diagnostics)
}

func brandingBody(ctx context.Context, plan, prior types.Object, patch bool) (map[string]any, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := map[string]any{}
	get := func(o types.Object, tf string) (string, bool) {
		if o.IsNull() || o.IsUnknown() {
			return "", false
		}
		v, ok := o.Attributes()[tf].(types.String)
		if !ok || v.IsNull() || v.IsUnknown() {
			return "", false
		}
		return v.ValueString(), true
	}
	for _, k := range brandingKeys {
		if s, ok := get(plan, k.tf); ok {
			out[k.api] = s
		} else if patch {
			if _, was := get(prior, k.tf); was {
				out[k.api] = nil // null clears the field
			}
		}
	}
	textsOf := func(o types.Object) (map[string]map[string]string, bool) {
		if o.IsNull() || o.IsUnknown() {
			return nil, false
		}
		v, ok := o.Attributes()["texts"].(types.Map)
		if !ok || v.IsNull() || v.IsUnknown() {
			return nil, false
		}
		res := map[string]map[string]string{}
		diags.Append(v.ElementsAs(ctx, &res, false)...)
		return res, true
	}
	if t, ok := textsOf(plan); ok {
		out["texts"] = t
	} else if patch {
		if _, was := textsOf(prior); was {
			out["texts"] = nil
		}
	}
	return out, diags
}

// logoFileOf returns the branding.logo_file of an object ("" when not set).
func logoFileOf(o types.Object) string {
	if o.IsNull() || o.IsUnknown() {
		return ""
	}
	v, ok := o.Attributes()["logo_file"].(types.String)
	if !ok || v.IsNull() || v.IsUnknown() {
		return ""
	}
	return v.ValueString()
}

// sameCSS reports whether two style texts differ only in spacing and the semicolon before a closing brace,
// because the API stores a cleaned-up form of the text it was given.
func sameCSS(a, b string) bool {
	norm := func(x string) string {
		x = strings.Join(strings.Fields(x), "")
		return strings.ReplaceAll(x, ";}", "}")
	}
	return norm(a) == norm(b)
}

// withLocalBranding puts the attributes the API does not return (logo_file) from the prior object into the one read from the API.
func withLocalBranding(fromAPI, prior types.Object) types.Object {
	// the API answers the cleaned-up form of custom_css: keep the written text when it means the same
	if !fromAPI.IsNull() && !prior.IsNull() && !prior.IsUnknown() {
		a, ok1 := fromAPI.Attributes()["custom_css"].(types.String)
		b, ok2 := prior.Attributes()["custom_css"].(types.String)
		if ok1 && ok2 && !a.IsNull() && !b.IsNull() && a.ValueString() != b.ValueString() && sameCSS(a.ValueString(), b.ValueString()) {
			vals := map[string]attr.Value{}
			for k, v := range fromAPI.Attributes() {
				vals[k] = v
			}
			vals["custom_css"] = b
			fromAPI, _ = types.ObjectValue(brandingAttrTypes(), vals)
		}
	}
	file := logoFileOf(prior)
	if file == "" {
		return fromAPI
	}
	vals := map[string]attr.Value{}
	if fromAPI.IsNull() {
		for k, t := range brandingAttrTypes() {
			vals[k] = nullOf(t)
		}
	} else {
		for k, v := range fromAPI.Attributes() {
			vals[k] = v
		}
	}
	vals["logo_file"] = types.StringValue(file)
	o, _ := types.ObjectValue(brandingAttrTypes(), vals)
	return o
}

func nullOf(t attr.Type) attr.Value {
	switch t.(type) {
	case types.MapType:
		return types.MapNull(t.(types.MapType).ElemType)
	}
	return types.StringNull()
}

func brandingFromAPI(m map[string]any) types.Object {
	vals := map[string]attr.Value{}
	any_ := false
	for _, k := range brandingKeys {
		if s, ok := m[k.api].(string); ok && s != "" {
			vals[k.tf] = types.StringValue(s)
			any_ = true
		} else {
			vals[k.tf] = types.StringNull()
		}
	}
	vals["logo_file"] = types.StringNull()
	vals["texts"] = types.MapNull(types.MapType{ElemType: types.StringType})
	if tm, ok := m["texts"].(map[string]any); ok && len(tm) > 0 {
		outer := map[string]attr.Value{}
		for key, langs := range tm {
			lm, _ := langs.(map[string]any)
			inner := map[string]attr.Value{}
			for lang, txt := range lm {
				if str, ok := txt.(string); ok {
					inner[lang] = types.StringValue(str)
				}
			}
			mv, _ := types.MapValue(types.StringType, inner)
			outer[key] = mv
		}
		if mv, d := types.MapValue(types.MapType{ElemType: types.StringType}, outer); !d.HasError() {
			vals["texts"] = mv
			any_ = true
		}
	}
	if !any_ {
		return types.ObjectNull(brandingAttrTypes())
	}
	o, _ := types.ObjectValue(brandingAttrTypes(), vals)
	return o
}

// fillFromAPI writes the server's answer into the model. The branding block keeps the planned value when given
// (so a server default never causes a plan difference); Read refreshes it from the API.
func fillFromAPI(m *tenantModel, t *client.Tenant, keepBranding bool) {
	m.ID = types.StringValue(t.Slug)
	m.Slug = types.StringValue(t.Slug)
	m.Name = types.StringValue(t.Name)
	m.Org = optString(t.Org)
	m.Providers = setOf(t.Providers)
	m.Tags = tagsToMap(t.Tags)
	m.Locked = types.BoolValue(t.Locked)
	m.MaxScopes = types.Int64Value(t.Limits.MaxScopesPerRequest)
	m.SigningAlg = optString(t.IDTokenSignedResponseAlg)
	m.AccessAlg = optString(t.AccessTokenSignedResponseAlg)
	m.Issuer = types.StringValue(t.Issuer)
	m.CreatedAt = types.StringValue(t.CreatedAt)
	if !keepBranding {
		m.Branding = brandingFromAPI(t.Branding)
	}
}

func (r *tenantResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan tenantModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	org := orgOrDefault(plan.Org, r.d)
	slugSet := !plan.Slug.IsNull() && !plan.Slug.IsUnknown() && plan.Slug.ValueString() != ""
	if org == "" && !slugSet {
		resp.Diagnostics.AddError("No organization and no slug", "Set `org` (or the provider `org`) to have a name assigned, or set `slug` when using a platform token.")
		return
	}
	body := map[string]any{}
	if slugSet {
		body["slug"] = plan.Slug.ValueString()
	}
	if !plan.Name.IsNull() && !plan.Name.IsUnknown() {
		body["name"] = plan.Name.ValueString()
	}
	if !plan.Providers.IsNull() && !plan.Providers.IsUnknown() {
		ps, d := stringSet(ctx, plan.Providers)
		resp.Diagnostics.Append(d...)
		body["providers"] = ps
	}
	if plan.Locked.ValueBool() {
		body["locked"] = true
	}
	if !plan.MaxScopes.IsUnknown() && !plan.MaxScopes.IsNull() && plan.MaxScopes.ValueInt64() != defaultMaxScopes {
		body["limits"] = map[string]any{"maxScopesPerRequest": plan.MaxScopes.ValueInt64()}
	}
	if !plan.SigningAlg.IsUnknown() && !plan.SigningAlg.IsNull() {
		body["idTokenSignedResponseAlg"] = plan.SigningAlg.ValueString()
	}
	if !plan.AccessAlg.IsUnknown() && !plan.AccessAlg.IsNull() {
		body["accessTokenSignedResponseAlg"] = plan.AccessAlg.ValueString()
	}
	if tg, d := tagsFromMap(ctx, plan.Tags); len(tg) > 0 {
		body["tags"] = tg
	} else {
		resp.Diagnostics.Append(d...)
	}
	b, d := brandingBody(ctx, plan.Branding, types.ObjectNull(brandingAttrTypes()), false)
	resp.Diagnostics.Append(d...)
	if len(b) > 0 {
		body["branding"] = b
	}
	if resp.Diagnostics.HasError() {
		return
	}
	t, err := r.d.Client.CreateTenant(ctx, org, body)
	if err != nil {
		apiErrorDiag(&resp.Diagnostics, "Could not create the tenant", err)
		return
	}
	fillFromAPI(&plan, t, true)
	if file := logoFileOf(plan.Branding); file != "" {
		if err := r.uploadLogo(ctx, t.Slug, file); err != nil {
			// the tenant exists: keep it, and let the next plan show the logo as a change to upload again
			plan.LogoSHA = types.StringValue("")
			resp.Diagnostics.AddWarning("The tenant was created but the logo could not be uploaded", err.Error()+"\n\nRun `terraform apply` again to retry the upload.")
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// uploadLogo reads the file and sends it to the logo endpoint.
func (r *tenantResource) uploadLogo(ctx context.Context, slug, file string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	_, err = r.d.Client.PutLogo(ctx, slug, http.DetectContentType(data), data)
	return err
}

// ModifyPlan records the hash of the logo file so a changed file is uploaded again.
func (r *tenantResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return
	}
	var branding types.Object
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("branding"), &branding)...)
	if resp.Diagnostics.HasError() {
		return
	}
	file := logoFileOf(branding)
	if file == "" {
		if branding.IsUnknown() {
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("logo_sha256"), types.StringUnknown())...)
			return
		}
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("logo_sha256"), types.StringNull())...)
		return
	}
	data, err := os.ReadFile(file)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("branding").AtName("logo_file"), "Cannot read the logo file", err.Error())
		return
	}
	sum := sha256.Sum256(data)
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("logo_sha256"), types.StringValue(hex.EncodeToString(sum[:])))...)
}

func (r *tenantResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st tenantModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	t, err := r.d.Client.GetTenant(ctx, st.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiErrorDiag(&resp.Diagnostics, "Could not read the tenant", err)
		return
	}
	prior := st.Branding
	fillFromAPI(&st, t, false)
	st.Branding = withLocalBranding(st.Branding, prior)
	resp.Diagnostics.Append(resp.State.Set(ctx, st)...)
}

func (r *tenantResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, st tenantModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := map[string]any{}
	if !plan.Name.IsUnknown() && !plan.Name.Equal(st.Name) {
		body["name"] = plan.Name.ValueString()
	}
	if !plan.Providers.IsUnknown() && !plan.Providers.Equal(st.Providers) {
		ps, d := stringSet(ctx, plan.Providers)
		resp.Diagnostics.Append(d...)
		body["providers"] = ps
	}
	if !plan.Locked.IsUnknown() && !plan.Locked.Equal(st.Locked) {
		body["locked"] = plan.Locked.ValueBool()
	}
	if !plan.MaxScopes.IsUnknown() && !plan.MaxScopes.Equal(st.MaxScopes) {
		body["limits"] = map[string]any{"maxScopesPerRequest": plan.MaxScopes.ValueInt64()}
	}
	if !plan.SigningAlg.IsUnknown() && !plan.SigningAlg.IsNull() && !plan.SigningAlg.Equal(st.SigningAlg) {
		body["idTokenSignedResponseAlg"] = plan.SigningAlg.ValueString()
	}
	if !plan.AccessAlg.IsUnknown() && !plan.AccessAlg.IsNull() && !plan.AccessAlg.Equal(st.AccessAlg) {
		body["accessTokenSignedResponseAlg"] = plan.AccessAlg.ValueString()
	}
	if !plan.Tags.IsUnknown() && !plan.Tags.Equal(st.Tags) {
		tg, d := tagsFromMap(ctx, plan.Tags)
		resp.Diagnostics.Append(d...)
		if tg == nil {
			tg = map[string]string{}
		}
		body["tags"] = tg
	}
	if !plan.Branding.Equal(st.Branding) {
		b, d := brandingBody(ctx, plan.Branding, st.Branding, true)
		resp.Diagnostics.Append(d...)
		if len(b) > 0 {
			body["branding"] = b
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if len(body) > 0 {
		t, err := r.d.Client.PatchTenant(ctx, st.ID.ValueString(), body)
		if err != nil {
			apiErrorDiag(&resp.Diagnostics, "Could not update the tenant", err)
			return
		}
		fillFromAPI(&plan, t, true)
	} else {
		plan.ID, plan.Slug, plan.Issuer, plan.CreatedAt = st.ID, st.Slug, st.Issuer, st.CreatedAt
		if plan.Name.IsUnknown() {
			plan.Name = st.Name
		}
		if plan.Org.IsUnknown() {
			plan.Org = st.Org
		}
		if plan.Providers.IsUnknown() {
			plan.Providers = st.Providers
		}
		if plan.Tags.IsUnknown() {
			plan.Tags = st.Tags
		}
		if plan.Locked.IsUnknown() {
			plan.Locked = st.Locked
		}
		if plan.MaxScopes.IsUnknown() {
			plan.MaxScopes = st.MaxScopes
		}
		if plan.SigningAlg.IsUnknown() {
			plan.SigningAlg = st.SigningAlg
		}
		if plan.AccessAlg.IsUnknown() {
			plan.AccessAlg = st.AccessAlg
		}
	}
	// the logo: upload when the file content changed, remove when the attribute was removed
	if !plan.LogoSHA.IsUnknown() && !plan.LogoSHA.Equal(st.LogoSHA) {
		if file := logoFileOf(plan.Branding); file != "" {
			if err := r.uploadLogo(ctx, st.ID.ValueString(), file); err != nil {
				plan.LogoSHA = st.LogoSHA
				resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
				apiErrorDiag(&resp.Diagnostics, "Could not upload the logo", err)
				return
			}
		} else if !st.LogoSHA.IsNull() {
			if err := r.d.Client.DeleteLogo(ctx, st.ID.ValueString()); err != nil && !client.IsNotFound(err) {
				plan.LogoSHA = st.LogoSHA
				resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
				apiErrorDiag(&resp.Diagnostics, "Could not remove the logo", err)
				return
			}
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *tenantResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st tenantModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.d.Client.DeleteTenant(ctx, st.ID.ValueString())
	if err == nil || client.IsNotFound(err) {
		return
	}
	if client.IsStatus(err, 409) {
		resp.Diagnostics.AddError("The tenant is locked",
			fmt.Sprintf("%s\n\nSet `locked = false` on the tenant, apply that change, then destroy it.", err))
		return
	}
	if client.IsStatus(err, 403) {
		resp.Diagnostics.AddError("The token may not delete this tenant",
			fmt.Sprintf("%s\n\nDeleting a tenant needs a platform token or an organization admin token (or an admin service account) of the tenant's own organization; read and tenant tokens cannot.", err))
		return
	}
	apiErrorDiag(&resp.Diagnostics, "Could not delete the tenant", err)
}

func (r *tenantResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), strings.TrimSpace(req.ID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("slug"), strings.TrimSpace(req.ID))...)
}

var _ = validator.String(nil)
