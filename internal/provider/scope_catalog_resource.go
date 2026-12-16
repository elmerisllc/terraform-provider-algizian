package provider

import (
	"context"
	"strings"

	"github.com/elmerisllc/terraform-provider-algizian/internal/client"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = (*scopeCatalogResource)(nil)
	_ resource.ResourceWithConfigure   = (*scopeCatalogResource)(nil)
	_ resource.ResourceWithImportState = (*scopeCatalogResource)(nil)
)

func NewScopeCatalogResource() resource.Resource { return &scopeCatalogResource{} }

type scopeCatalogResource struct{ d *Data }

type scopeCatalogModel struct {
	ID              types.String `tfsdk:"id"`
	Tenant          types.String `tfsdk:"tenant"`
	DefaultLanguage types.String `tfsdk:"default_language"`
	Scopes          types.Map    `tfsdk:"scopes"`
}

type scopeModel struct {
	Description types.Map  `tfsdk:"description"`
	Essential   types.Bool `tfsdk:"essential"`
}

var scopeAttrTypes = map[string]attr.Type{"description": types.MapType{ElemType: types.StringType}, "essential": types.BoolType}

func (r *scopeCatalogResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_scope_catalog"
}

func (r *scopeCatalogResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The scope catalog of a tenant: plain-words descriptions of its own scopes that the consent screen shows instead of the raw scope name. " +
			"The resource owns the whole catalog: scopes that are not listed are removed, and destroying the resource empties the catalog. " +
			"Standard scopes (`openid`, `profile`, `email`, `offline_access`) are worded by Algizian and cannot be listed. _Added in 0.2.0._",
		Attributes: map[string]schema.Attribute{
			"id":     schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"tenant": schema.StringAttribute{Required: true, Description: "Slug of the tenant.", PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"default_language": schema.StringAttribute{
				Optional:    true,
				Description: "Language tag (BCP 47, for example `en`) tried when the visitor's language has no description. `en` when left out.",
			},
			"scopes": schema.MapNestedAttribute{
				Required:    true,
				Description: "The scopes by name, for example `invoices:manage`. At most 1000 scopes, 8 languages per scope, 200 characters per description.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"description": schema.MapAttribute{
							Required: true, ElementType: types.StringType,
							Description: "The text per language tag, for example `{ en = \"See your invoices\", de = \"Rechnungen ansehen\" }`.",
						},
						"essential": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false), Description: "`true` when the app cannot work without this scope."},
					},
				},
			},
		},
	}
}

func (r *scopeCatalogResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.d = configure(req.ProviderData, &resp.Diagnostics)
}

func (m scopeCatalogModel) body(ctx context.Context) (map[string]any, error) {
	scopes := map[string]scopeModel{}
	if diags := m.Scopes.ElementsAs(ctx, &scopes, false); diags.HasError() {
		return nil, errFromDiags(diags.Errors()[0].Detail())
	}
	out := map[string]any{}
	for name, s := range scopes {
		desc := map[string]string{}
		if diags := s.Description.ElementsAs(ctx, &desc, false); diags.HasError() {
			return nil, errFromDiags(diags.Errors()[0].Detail())
		}
		out[name] = map[string]any{"description": desc, "essential": s.Essential.ValueBool()}
	}
	b := map[string]any{"scopes": out}
	if !m.DefaultLanguage.IsNull() && !m.DefaultLanguage.IsUnknown() {
		b["defaultLanguage"] = m.DefaultLanguage.ValueString()
	}
	return b, nil
}

type diagErr string

func (e diagErr) Error() string   { return string(e) }
func errFromDiags(s string) error { return diagErr(s) }

func (r *scopeCatalogResource) apply(ctx context.Context, m *scopeCatalogModel) error {
	b, err := m.body(ctx)
	if err != nil {
		return err
	}
	if err := r.d.Client.ReplaceScopeCatalog(ctx, m.Tenant.ValueString(), b); err != nil {
		return err
	}
	m.ID = m.Tenant
	return nil
}

func (r *scopeCatalogResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan scopeCatalogModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.apply(ctx, &plan); err != nil {
		apiErrorDiag(&resp.Diagnostics, "Could not set the scope catalog", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *scopeCatalogResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan scopeCatalogModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.apply(ctx, &plan); err != nil {
		apiErrorDiag(&resp.Diagnostics, "Could not update the scope catalog", err)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// Read keeps the spelling of a language tag the configuration used (the server writes `de-AT` for `de-at`).
func (r *scopeCatalogResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var st scopeCatalogModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cat, err := r.d.Client.GetScopeCatalog(ctx, st.Tenant.ValueString())
	if client.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiErrorDiag(&resp.Diagnostics, "Could not read the scope catalog", err)
		return
	}
	prior := map[string]scopeModel{}
	if !st.Scopes.IsNull() {
		st.Scopes.ElementsAs(ctx, &prior, false)
	}
	elems := map[string]attr.Value{}
	for _, e := range cat.Scopes {
		spelled := map[string]string{}
		if p, ok := prior[e.Scope]; ok {
			var old map[string]string
			p.Description.ElementsAs(ctx, &old, false)
			for tag := range old {
				for have := range e.Description {
					if strings.EqualFold(tag, have) {
						spelled[have] = tag
					}
				}
			}
		}
		desc := map[string]attr.Value{}
		for tag, text := range e.Description {
			k := tag
			if s, ok := spelled[tag]; ok {
				k = s
			}
			desc[k] = types.StringValue(text)
		}
		obj, diags := types.ObjectValue(scopeAttrTypes, map[string]attr.Value{
			"description": types.MapValueMust(types.StringType, desc),
			"essential":   types.BoolValue(e.Essential),
		})
		resp.Diagnostics.Append(diags...)
		elems[e.Scope] = obj
	}
	st.Scopes = types.MapValueMust(types.ObjectType{AttrTypes: scopeAttrTypes}, elems)
	st.DefaultLanguage = types.StringNull()
	if cat.DefaultLanguage != nil {
		st.DefaultLanguage = types.StringValue(*cat.DefaultLanguage)
		if !req.State.Raw.IsNull() {
			var old types.String
			req.State.GetAttribute(ctx, path.Root("default_language"), &old)
			if !old.IsNull() && strings.EqualFold(old.ValueString(), *cat.DefaultLanguage) {
				st.DefaultLanguage = old
			}
		}
	}
	st.ID = st.Tenant
	resp.Diagnostics.Append(resp.State.Set(ctx, st)...)
}

// Delete empties the catalog.
func (r *scopeCatalogResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var st scopeCatalogModel
	resp.Diagnostics.Append(req.State.Get(ctx, &st)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.d.Client.ReplaceScopeCatalog(ctx, st.Tenant.ValueString(), map[string]any{"scopes": map[string]any{}})
	if err != nil && !client.IsNotFound(err) {
		apiErrorDiag(&resp.Diagnostics, "Could not empty the scope catalog", err)
	}
}

// ImportState takes the tenant slug.
func (r *scopeCatalogResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("tenant"), req.ID)...)
}
