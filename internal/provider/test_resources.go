package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/elmerisllc/terraform-provider-algizian/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = (*testUserResource)(nil)
	_ resource.ResourceWithConfigure   = (*testUserResource)(nil)
	_ resource.ResourceWithImportState = (*testUserResource)(nil)
	_ resource.Resource                = (*testLoginTokenResource)(nil)
	_ resource.ResourceWithConfigure   = (*testLoginTokenResource)(nil)
)

func NewTestUserResource() resource.Resource       { return &testUserResource{} }
func NewTestLoginTokenResource() resource.Resource { return &testLoginTokenResource{} }

func replace() []planmodifier.String {
	return []planmodifier.String{stringplanmodifier.RequiresReplace()}
}

// ---- test user

type testUserResource struct{ d *Data }

type testUserModel struct {
	ID     types.String `tfsdk:"id"`
	Tenant types.String `tfsdk:"tenant"`
	Email  types.String `tfsdk:"email"`
	Name   types.String `tfsdk:"name"`
	UserID types.String `tfsdk:"user_id"`
}

func (r *testUserResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_test_user"
}

func (r *testUserResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A test user of a tenant, for automated sign-in tests. It has a verified email address and signs in only through a one-time login link " +
			"(see `algizian_test_login_token`), never through a social account or a mailbox. The tenant's `providers` must include `test`. " +
			"A test user cannot be changed: every change replaces it. _Added in 0.5.0._",
		Attributes: map[string]schema.Attribute{
			"id":      schema.StringAttribute{Computed: true, Description: "The user id (`test_...`).", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"tenant":  schema.StringAttribute{Required: true, Description: "Slug of the tenant.", PlanModifiers: replace()},
			"email":   schema.StringAttribute{Required: true, Description: "Email address, counted as verified. Two test users of a tenant cannot share one.", PlanModifiers: replace()},
			"name":    schema.StringAttribute{Optional: true, Description: "Display name.", PlanModifiers: replace()},
			"user_id": schema.StringAttribute{Optional: true, Computed: true, Description: "The id to use: `test_` followed by letters, digits, `-` or `_`. Chosen by Algizian when not set.", PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace(), stringplanmodifier.UseStateForUnknown()}},
		},
	}
}

func (r *testUserResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.d = configure(req.ProviderData, &resp.Diagnostics)
}

func (r *testUserResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan testUserModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body := map[string]any{"email": plan.Email.ValueString()}
	if !plan.Name.IsNull() {
		body["name"] = plan.Name.ValueString()
	}
	if !plan.UserID.IsNull() && !plan.UserID.IsUnknown() {
		body["id"] = plan.UserID.ValueString()
	}
	u, err := r.d.Client.CreateTestUser(ctx, plan.Tenant.ValueString(), body)
	if err != nil {
		apiErrorDiag(&resp.Diagnostics, "Could not create the test user", err)
		return
	}
	plan.ID, plan.UserID = types.StringValue(u.ID), types.StringValue(u.ID)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *testUserResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st testUserModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	u, err := r.d.Client.GetUser(ctx, st.Tenant.ValueString(), st.ID.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiErrorDiag(&resp.Diagnostics, "Could not read the test user", err)
		return
	}
	if u.Email != "" {
		st.Email = types.StringValue(u.Email)
	}
	if u.Name != "" {
		st.Name = types.StringValue(u.Name)
	}
	st.UserID = st.ID
	resp.Diagnostics.Append(resp.State.Set(ctx, st)...)
}

func (r *testUserResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Test users are replaced, not updated", "Every attribute of algizian_test_user forces a new user. This is a bug in the provider.")
}

func (r *testUserResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st testUserModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.d.Client.DeleteTestUser(ctx, st.Tenant.ValueString(), st.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		apiErrorDiag(&resp.Diagnostics, "Could not delete the test user", err)
	}
}

// ImportState takes `<tenant>/<user id>`.
func (r *testUserResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		resp.Diagnostics.AddError("Bad import id", "Use `<tenant slug>/<test user id>`, for example `acme/test_ci`.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("tenant"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("user_id"), parts[1])...)
}

// ---- test:login token

type testLoginTokenResource struct{ d *Data }

type testLoginTokenModel struct {
	ID        types.String `tfsdk:"id"`
	Tenant    types.String `tfsdk:"tenant"`
	Name      types.String `tfsdk:"name"`
	Token     types.String `tfsdk:"token"`
	Prefix    types.String `tfsdk:"prefix"`
	CreatedAt types.String `tfsdk:"created_at"`
}

func (r *testLoginTokenResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_test_login_token"
}

func (r *testLoginTokenResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A `test:login` token of one tenant: the narrow credential your tests use to ask for a one-time login link of a test user " +
			"(`POST /tenants/{tenant}/test-logins`). It can do nothing else. The token is shown once by the API and stored in the Terraform state (sensitive): " +
			"write it to a secret store from the configuration, and protect the state. Any change replaces the token. _Added in 0.5.0._",
		Attributes: map[string]schema.Attribute{
			"id":         schema.StringAttribute{Computed: true, Description: "The token id (not the secret).", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"tenant":     schema.StringAttribute{Required: true, Description: "Slug of the tenant.", PlanModifiers: replace()},
			"name":       schema.StringAttribute{Required: true, Description: "A label for the token, 1 to 80 characters.", PlanModifiers: replace()},
			"token":      schema.StringAttribute{Computed: true, Sensitive: true, Description: "The secret.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"prefix":     schema.StringAttribute{Computed: true, Description: "First characters of the token, as the API lists them.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"created_at": schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
		},
	}
}

func (r *testLoginTokenResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.d = configure(req.ProviderData, &resp.Diagnostics)
}

func (r *testLoginTokenResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan testLoginTokenModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	t, err := r.d.Client.CreateTenantToken(ctx, plan.Tenant.ValueString(), map[string]any{"name": plan.Name.ValueString(), "scope": "test:login"})
	if err != nil {
		apiErrorDiag(&resp.Diagnostics, "Could not create the test login token", err)
		return
	}
	plan.ID, plan.Token, plan.Prefix, plan.CreatedAt = types.StringValue(t.ID), types.StringValue(t.Token), optString(t.Prefix), optString(t.CreatedAt)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *testLoginTokenResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st testLoginTokenModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	list, err := r.d.Client.ListTenantTokens(ctx, st.Tenant.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiErrorDiag(&resp.Diagnostics, "Could not list the tokens", err)
		return
	}
	for _, t := range list {
		if t.ID == st.ID.ValueString() {
			st.Prefix = optString(t.Prefix)
			resp.Diagnostics.Append(resp.State.Set(ctx, st)...)
			return
		}
	}
	resp.State.RemoveResource(ctx) // revoked: Terraform plans a new one
}

func (r *testLoginTokenResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Tokens are replaced, not updated", fmt.Sprintf("Every attribute of %s forces a new token. This is a bug in the provider.", "algizian_test_login_token"))
}

func (r *testLoginTokenResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st testLoginTokenModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.d.Client.DeleteTenantToken(ctx, st.Tenant.ValueString(), st.ID.ValueString()); err != nil && !client.IsNotFound(err) {
		apiErrorDiag(&resp.Diagnostics, "Could not revoke the token", err)
	}
}
