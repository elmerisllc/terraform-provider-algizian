package provider

import (
	"context"
	"strings"

	"github.com/elmerisllc/terraform-provider-algizian/internal/client"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = (*clientResource)(nil)
	_ resource.ResourceWithConfigure   = (*clientResource)(nil)
	_ resource.ResourceWithImportState = (*clientResource)(nil)
)

func NewClientResource() resource.Resource { return &clientResource{} }

type clientResource struct{ d *Data }

type clientModel struct {
	ID             types.String `tfsdk:"id"`
	Tenant         types.String `tfsdk:"tenant"`
	Name           types.String `tfsdk:"name"`
	RedirectURIs   types.List   `tfsdk:"redirect_uris"`
	Type           types.String `tfsdk:"type"`
	FirstParty     types.Bool   `tfsdk:"first_party"`
	GrantTypes     types.Set    `tfsdk:"grant_types"`
	RequiredScopes types.Set    `tfsdk:"required_scopes"`
	PostLogoutURIs types.List   `tfsdk:"post_logout_redirect_uris"`
	MetadataClaims types.Set    `tfsdk:"metadata_claims"`
	LoginPrompt    types.String `tfsdk:"login_prompt"`
	IdentityClaims types.String `tfsdk:"identity_claims"`
	SigningAlg     types.String `tfsdk:"id_token_signed_response_alg"`
	AccessAlg      types.String `tfsdk:"access_token_signed_response_alg"`
	AccessFormat   types.String `tfsdk:"access_token_format"`
	Tags           types.Map    `tfsdk:"tags"`
	ClientSecret   types.String `tfsdk:"client_secret"`
	Registration   types.String `tfsdk:"registration"`
}

func (r *clientResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_client"
}

func (r *clientResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "An OAuth/OIDC client of a tenant. The authorization code flow with PKCE `S256` is required for every client. " +
			"The `client_secret` of a confidential client is returned once at creation and kept in the Terraform state (sensitive): protect the state.",
		Attributes: map[string]schema.Attribute{
			"id":     schema.StringAttribute{Computed: true, Description: "The client id (`c_...`), also the `client_id` of the OIDC flow.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"tenant": schema.StringAttribute{Required: true, Description: "Slug of the tenant.", PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"name":   schema.StringAttribute{Required: true, Description: "1 to 80 characters."},
			"redirect_uris": schema.ListAttribute{
				Required: true, ElementType: types.StringType,
				Description: "Allowed redirect URIs (1 to 20): https, or `http://localhost` / loopback for development, or a custom scheme for native apps.",
			},
			"type": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("public"),
				Description:   "`public` (browser and mobile apps, no secret) or `confidential` (server-side, has a secret). Cannot be changed.",
				Validators:    []validator.String{stringvalidator.OneOf("public", "confidential")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"first_party": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true), Description: "A first-party client skips the consent screen."},
			"grant_types": schema.SetAttribute{
				Optional: true, Computed: true, ElementType: types.StringType,
				Default:     setdefault.StaticValue(setOf([]string{"authorization_code", "refresh_token"})),
				Description: "`authorization_code` and/or `refresh_token`.",
			},
			"required_scopes": schema.SetAttribute{
				Optional: true, Computed: true, ElementType: types.StringType,
				Default:     setdefault.StaticValue(setOf([]string{})),
				Description: "Scopes the person cannot switch off on the consent screen (up to 20), besides `openid` and the scopes the tenant's scope catalog marks `essential`. Only matters when `first_party` is false. _Added in 0.3.0._",
			},
			"metadata_claims": schema.SetAttribute{
				Optional: true, Computed: true, ElementType: types.StringType,
				Default:     setdefault.StaticValue(setOf([]string{})),
				Description: "Top-level keys of the user metadata that become claims in this client's ID token and userinfo (up to 20; a key must not be a standard claim name such as `email`). Metadata is never in a token unless a client lists the key here, and never in access tokens. _Added in 0.7.0._",
			},
			"post_logout_redirect_uris": schema.ListAttribute{
				Optional: true, Computed: true, ElementType: types.StringType,
				Default:     listdefault.StaticValue(listOf([]string{})),
				Description: "Exact addresses the end-session endpoint (`/logout`) may send the person back to (0 to 20; same rules as `redirect_uris`). A client without any keeps the older rule that only an address on the same site is accepted, so set them for a sign-out that returns to your app. _Added in 0.5.0._",
			},
			"login_prompt": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("default"),
				Description: "`default` (the usual single sign-on) or `always`: every sign-in request of this client shows the sign-in screen, as if `prompt=login` were sent, even when the person has a live session, and `prompt=none` is answered with `login_required`. Use `always` for mobile apps whose sign-out cannot end the browser session. _Added in 0.6.0._",
				Validators:  []validator.String{stringvalidator.OneOf("always", "default")},
			},
			"identity_claims": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("off"),
				Description: "Whether this client gets the person's linked sign-in identities as the claim `identities`, a list of `{provider, subject}` entries (for example the 17-digit Steam ID of a Steam sign-in): `off` (the default, no identity claim), `userinfo` (in the userinfo response) or `id_token` (in the userinfo response and in the ID token, which makes the token larger). Never in access tokens; an entry carries only the provider and the provider's id, no email address.",
				Validators:  []validator.String{stringvalidator.OneOf("off", "userinfo", "id_token")},
			},
			"id_token_signed_response_alg": schema.StringAttribute{
				Optional: true, Computed: true,
				Description:   "Signing algorithm of the ID tokens of this client: `RS256` (the default for everything), `ES256`, or the opt-in post-quantum `ML-DSA-44`, `ML-DSA-65`, `ML-DSA-87` (case-sensitive; only if the app's token library verifies ML-DSA and AKP keys). The access token has its own `access_token_signed_response_alg`. Left out, a new client takes the tenant's value (`RS256` when the tenant has none) and the value is then kept: changing the tenant later does not change existing clients. _Added in 0.6.0._",
				Validators:    []validator.String{stringvalidator.OneOf("RS256", "ES256", "ML-DSA-44", "ML-DSA-65", "ML-DSA-87")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"access_token_signed_response_alg": schema.StringAttribute{
				Optional: true, Computed: true,
				Description:   "Signing algorithm of the access tokens (`at+jwt`) of this client, chosen separately from `id_token_signed_response_alg`: `RS256` (the default for everything), `ES256`, or the opt-in post-quantum `ML-DSA-44`, `ML-DSA-65`, `ML-DSA-87` (case-sensitive). Left out, a new client takes the tenant's `access_token_signed_response_alg`, except that a client whose ID token is ML-DSA gets the same ML-DSA value; the value is then kept: changing the tenant later does not change existing clients. Every API that verifies the token must support the algorithm; ML-DSA tokens are 3.6 to 6.6 KB in every `Authorization` header. _Added in 0.7.0._",
				Validators:    []validator.String{stringvalidator.OneOf("RS256", "ES256", "ML-DSA-44", "ML-DSA-65", "ML-DSA-87")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"access_token_format": schema.StringAttribute{
				Optional: true, Computed: true,
				Description:   "Format of the access tokens of this client: `jwt` (the default: a signed `at+jwt` that your API verifies offline) or `opaque` (a short random reference token that your API checks at the introspection endpoint `/introspect`, with the client id and secret of a confidential client; revoked at once, carries no claims, and `access_token_signed_response_alg` then has no effect). Left out, a new client takes the tenant's value (`jwt` when the tenant has none) and the value is then kept. Needs an Algizian service that has the setting; an older service ignores the argument and keeps `jwt`.",
				Validators:    []validator.String{stringvalidator.OneOf("jwt", "opaque")},
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"tags": schema.MapAttribute{Optional: true, Computed: true, ElementType: types.StringType, Description: tagsSchemaDescription, PlanModifiers: []planmodifier.Map{mapplanmodifier.UseStateForUnknown()}},
			"client_secret": schema.StringAttribute{
				Computed: true, Sensitive: true,
				Description:   "Shown once by the API for `confidential` clients; null for public clients, and null after an import.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"registration": schema.StringAttribute{Computed: true, Description: "How the client was registered: `api` for this resource.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		},
	}
}

func (r *clientResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.d = configure(req.ProviderData, &resp.Diagnostics)
}

func (m *clientModel) fill(c *client.OIDCClient) {
	m.ID = types.StringValue(c.ID)
	m.Tenant = types.StringValue(c.Tenant)
	m.Name = types.StringValue(c.Name)
	m.RedirectURIs = listOf(c.RedirectURIs)
	m.Type = types.StringValue(c.Type)
	m.FirstParty = types.BoolValue(c.FirstParty)
	m.GrantTypes = setOf(c.GrantTypes)
	m.RequiredScopes = setOf(c.RequiredScopes)
	m.MetadataClaims = setOf(c.MetadataClaims)
	m.PostLogoutURIs = listOf(c.PostLogoutRedirectURIs)
	m.LoginPrompt = types.StringValue(c.LoginPrompt)
	if c.LoginPrompt == "" {
		m.LoginPrompt = types.StringValue("default")
	}
	m.IdentityClaims = types.StringValue(c.IdentityClaims)
	if c.IdentityClaims == "" {
		m.IdentityClaims = types.StringValue("off")
	}
	m.SigningAlg = optString(c.IDTokenSignedResponseAlg)
	m.AccessAlg = optString(c.AccessTokenSignedResponseAlg)
	m.AccessFormat = types.StringValue(c.AccessTokenFormat)
	if c.AccessTokenFormat == "" {
		m.AccessFormat = types.StringValue("jwt")
	}
	m.Tags = tagsToMap(c.Tags)
	m.Registration = types.StringValue(c.Registration)
}

func (r *clientResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan clientModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	uris, d := stringList(ctx, plan.RedirectURIs)
	resp.Diagnostics.Append(d...)
	grants, d := stringSet(ctx, plan.GrantTypes)
	resp.Diagnostics.Append(d...)
	required, d := stringSet(ctx, plan.RequiredScopes)
	resp.Diagnostics.Append(d...)
	claims, d := stringSet(ctx, plan.MetadataClaims)
	resp.Diagnostics.Append(d...)
	if claims == nil {
		claims = []string{}
	}
	logout, d := stringList(ctx, plan.PostLogoutURIs)
	resp.Diagnostics.Append(d...)
	if logout == nil {
		logout = []string{}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	body := map[string]any{
		"name": plan.Name.ValueString(), "redirectUris": uris, "type": plan.Type.ValueString(),
		"firstParty": plan.FirstParty.ValueBool(), "grantTypes": grants, "requiredScopes": required, "metadataClaims": claims,
		"postLogoutRedirectUris": logout, "loginPrompt": plan.LoginPrompt.ValueString(), "identityClaims": plan.IdentityClaims.ValueString(),
	}
	if !plan.SigningAlg.IsUnknown() && !plan.SigningAlg.IsNull() {
		body["idTokenSignedResponseAlg"] = plan.SigningAlg.ValueString()
	}
	if !plan.AccessAlg.IsUnknown() && !plan.AccessAlg.IsNull() {
		body["accessTokenSignedResponseAlg"] = plan.AccessAlg.ValueString()
	}
	if !plan.AccessFormat.IsUnknown() && !plan.AccessFormat.IsNull() {
		body["accessTokenFormat"] = plan.AccessFormat.ValueString()
	}
	tg, d := tagsFromMap(ctx, plan.Tags)
	resp.Diagnostics.Append(d...)
	if len(tg) > 0 {
		body["tags"] = tg
	}
	c, err := r.d.Client.CreateClient(ctx, plan.Tenant.ValueString(), body)
	if err != nil {
		apiErrorDiag(&resp.Diagnostics, "Could not create the client", err)
		return
	}
	plan.fill(c)
	plan.ClientSecret = optString(c.ClientSecret)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *clientResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st clientModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c, err := r.d.Client.GetClient(ctx, st.Tenant.ValueString(), st.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiErrorDiag(&resp.Diagnostics, "Could not read the client", err)
		return
	}
	st.fill(c) // the secret is never returned again: the state keeps it
	resp.Diagnostics.Append(resp.State.Set(ctx, st)...)
}

func (r *clientResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, st clientModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	uris, d := stringList(ctx, plan.RedirectURIs)
	resp.Diagnostics.Append(d...)
	grants, d := stringSet(ctx, plan.GrantTypes)
	resp.Diagnostics.Append(d...)
	required, d := stringSet(ctx, plan.RequiredScopes)
	resp.Diagnostics.Append(d...)
	claims, d := stringSet(ctx, plan.MetadataClaims)
	resp.Diagnostics.Append(d...)
	if claims == nil {
		claims = []string{}
	}
	logout, d := stringList(ctx, plan.PostLogoutURIs)
	resp.Diagnostics.Append(d...)
	if logout == nil {
		logout = []string{}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	body := map[string]any{
		"name": plan.Name.ValueString(), "redirectUris": uris, "firstParty": plan.FirstParty.ValueBool(), "grantTypes": grants, "requiredScopes": required, "metadataClaims": claims,
		"postLogoutRedirectUris": logout, "loginPrompt": plan.LoginPrompt.ValueString(), "identityClaims": plan.IdentityClaims.ValueString(),
	}
	if !plan.SigningAlg.IsUnknown() && !plan.SigningAlg.IsNull() && !plan.SigningAlg.Equal(st.SigningAlg) {
		body["idTokenSignedResponseAlg"] = plan.SigningAlg.ValueString()
	}
	if !plan.AccessAlg.IsUnknown() && !plan.AccessAlg.IsNull() && !plan.AccessAlg.Equal(st.AccessAlg) {
		body["accessTokenSignedResponseAlg"] = plan.AccessAlg.ValueString()
	}
	if !plan.AccessFormat.IsUnknown() && !plan.AccessFormat.IsNull() && !plan.AccessFormat.Equal(st.AccessFormat) {
		body["accessTokenFormat"] = plan.AccessFormat.ValueString()
	}
	if !plan.Tags.IsUnknown() {
		tg, d := tagsFromMap(ctx, plan.Tags)
		resp.Diagnostics.Append(d...)
		if tg == nil {
			tg = map[string]string{}
		}
		body["tags"] = tg
	}
	c, err := r.d.Client.PatchClient(ctx, st.Tenant.ValueString(), st.ID.ValueString(), body)
	if err != nil {
		apiErrorDiag(&resp.Diagnostics, "Could not update the client", err)
		return
	}
	plan.fill(c)
	plan.ClientSecret = st.ClientSecret
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *clientResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st clientModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.d.Client.DeleteClient(ctx, st.Tenant.ValueString(), st.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		apiErrorDiag(&resp.Diagnostics, "Could not delete the client", err)
	}
}

// ImportState takes `<tenant>/<client id>`. The secret of a confidential client cannot be imported.
func (r *clientResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		resp.Diagnostics.AddError("Bad import id", "Use `<tenant slug>/<client id>`, for example `acme/c_abc123`.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("tenant"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}
