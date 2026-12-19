package authz

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/roles"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

type RoleDefinitionView struct {
	app.RoleDefinition
	Assignment RoleAssignmentMetadata `json:"assignment"`
}

type RoleAssignmentMetadata struct {
	Presentation                    *RolePresentation          `json:"presentation,omitempty"`
	SupportedScopes                 []permissions.ResourceKind `json:"supported_scopes"`
	Operations                      []permissions.OperationID  `json:"operations"`
	PermissionDetails               RolePermissionDetails      `json:"permission_details"`
	Eligible                        bool                       `json:"eligible"`
	Reason                          string                     `json:"reason"`
	EligibilityBasis                string                     `json:"eligibility_basis"`
	ManagementAuthorizationRequired bool                       `json:"management_authorization_required"`
	Warnings                        []string                   `json:"warnings"`
	CatalogRevision                 string                     `json:"catalog_revision"`
}

type RolePresentation struct {
	Grid       *RoleGridPlacement `json:"grid,omitempty"`
	Summary    string             `json:"summary,omitempty"`
	Exclusions []string           `json:"exclusions,omitempty" extensions:"x-omitempty"`
}

type RoleGridPlacement struct {
	Row    string `json:"row"`
	Column string `json:"column"`
}

type RolePermissionDetails struct {
	Bundles    []permissions.BundleDefinition    `json:"bundles"`
	Operations []permissions.OperationDefinition `json:"operations"`
}

// Help users choose between roles:
//
//   - Summarize the work the role enables in one short sentence.
//   - If the role adds just one capability over another role, name it.
//   - List only surprising exclusions, such as app deletion for App Admin.
//   - Aim for at most three short exclusions. Omit them if none stand out.
//   - Describe what this role omits. Other bindings may grant it.
//   - Recheck the copy against expanded permissions whenever bundles change.
var standardRolePresentation = map[roles.Key]RolePresentation{
	roles.OrgReader: {
		Grid:       &RoleGridPlacement{Row: "org", Column: "reader"},
		Summary:    "View org resources, apps and installs, and start Slack connections.",
		Exclusions: []string{"Changing app or install configuration", "Running deployments", "Managing access"},
	},
	roles.OrgEditor: {
		Grid:    &RoleGridPlacement{Row: "org", Column: "editor"},
		Summary: "Create and operate apps and installs, control runners, and manage Slack, webhooks and external triggers.",
		Exclusions: []string{
			"Deleting apps or removing install records",
			"Managing org settings, access or API tokens",
			"Managing cloud and source control connections or image repositories",
			"Running ad hoc actions or notebook cells",
		},
	},
	roles.OrgAdmin: {
		Grid:    &RoleGridPlacement{Row: "org", Column: "admin"},
		Summary: "Manage the org, its resources, integrations, credentials and access.",
	},
	roles.AppReader: {
		Grid:       &RoleGridPlacement{Row: "app", Column: "reader"},
		Summary:    "View app configuration, branches, builds and installs.",
		Exclusions: []string{"Changing configuration", "Starting builds or deployments"},
	},
	roles.AppEditor: {
		Grid:       &RoleGridPlacement{Row: "app", Column: "editor"},
		Summary:    "Configure apps, sync branches, run builds, create installs and deploy to them.",
		Exclusions: []string{"Creating or deleting apps", "Removing install records", "Running ad hoc actions or notebook cells"},
	},
	roles.AppAdmin: {
		Grid:       &RoleGridPlacement{Row: "app", Column: "admin"},
		Summary:    "Everything in App Editor, plus deleting or forgetting install and installed component records.",
		Exclusions: []string{"Creating or deleting apps", "Running ad hoc actions or notebook cells", "Managing access"},
	},
	roles.MarketplaceSignup: {
		Summary:    "Call the AWS Marketplace enroll and launch endpoints from a vendor-hosted signup page.",
		Exclusions: []string{"Reading or changing apps and installs"},
	},
	roles.InstallReader: {
		Grid:       &RoleGridPlacement{Row: "install", Column: "reader"},
		Summary:    "View install inputs, state, releases, workflows, logs and runner health.",
		Exclusions: []string{"Changing inputs", "Running deployments or controlling runners"},
	},
	roles.InstallEditor: {
		Grid:       &RoleGridPlacement{Row: "install", Column: "editor"},
		Summary:    "Configure installs, deploy builds, run configured actions and control workflows and runners.",
		Exclusions: []string{"Creating installs", "Removing install records", "Running ad hoc actions or notebook cells"},
	},
	roles.InstallAdmin: {
		Grid:       &RoleGridPlacement{Row: "install", Column: "admin"},
		Summary:    "Everything in Install Editor, plus deleting or forgetting install and installed component records.",
		Exclusions: []string{"Creating installs", "Changing app configuration", "Running ad hoc actions or notebook cells"},
	},
}

type assignmentCatalogRow struct {
	app.RoleDefinition
	Permissions []byte `gorm:"column:permissions" json:"permissions"`
	Scopes      []byte `gorm:"column:scopes" json:"scopes"`
	DeletedAt   uint64 `gorm:"column:deleted_at" json:"deleted_at"`
}

type RoleCatalog struct {
	Revision     string
	Definitions  map[string]*app.RoleDefinition
	WorkloadOnly map[string]bool
}

// LoadRoleCatalog reads every stored org role definition once. Definitions
// holds live, parseable rows; WorkloadOnly also covers retired and malformed rows.
func (c *Client) LoadRoleCatalog(ctx context.Context, orgID string) (*RoleCatalog, error) {
	catalog, err := permissions.DefaultCatalog()
	if err != nil {
		return nil, err
	}
	rows, revision, err := c.loadAssignmentCatalog(ctx, orgID, catalog)
	if err != nil {
		return nil, err
	}
	result := &RoleCatalog{Revision: revision, Definitions: make(map[string]*app.RoleDefinition, len(rows)), WorkloadOnly: make(map[string]bool, len(rows))}
	for _, row := range rows {
		result.WorkloadOnly[row.ID] = row.WorkloadOnly
		if row.DeletedAt != 0 {
			continue
		}
		definition := row.RoleDefinition
		if json.Unmarshal(row.Permissions, &definition.Permissions) != nil || json.Unmarshal(row.Scopes, &definition.Scopes) != nil {
			continue
		}
		result.Definitions[definition.ID] = &definition
	}
	return result, nil
}

func (c *Client) loadAssignmentCatalog(ctx context.Context, orgID string, catalog *permissions.Catalog) ([]assignmentCatalogRow, string, error) {
	if orgID == "" {
		return nil, "", fmt.Errorf("assignment catalog requires an organization ID")
	}
	var rows []assignmentCatalogRow
	if err := c.db.WithContext(ctx).Unscoped().Model(&app.RoleDefinition{}).
		Select("id", "org_id", "system_key", "title", "description", "permissions", "scopes", "managed", "workload_only", "created_by_id", "created_at", "updated_at", "deleted_at").
		Where(app.RoleDefinition{OrgID: orgID}).Order("title, id").Find(&rows).Error; err != nil {
		return nil, "", err
	}
	state, err := json.Marshal(struct {
		Revision     string                         `json:"revision"`
		Rows         []assignmentCatalogRow         `json:"rows"`
		Presentation map[roles.Key]RolePresentation `json:"presentation"`
	}{Revision: catalog.Revision(), Rows: rows, Presentation: standardRolePresentation})
	if err != nil {
		return nil, "", err
	}
	hash := sha256.Sum256(state)
	return rows, hex.EncodeToString(hash[:]), nil
}

func (c *Client) AssignmentCatalog(ctx context.Context, orgID string) ([]RoleDefinitionView, string, error) {
	ctx = cctx.Snapshot(ctx)
	contextOrg, err := cctx.OrgIDFromContext(ctx)
	if err != nil || contextOrg != orgID || orgID == "" {
		return nil, "", stderr.ErrAuthorization{Err: fmt.Errorf("organization context does not match"), Description: "organization access denied"}
	}
	accountID, err := cctx.AccountIDFromContext(ctx)
	if err != nil || accountID == "" {
		return nil, "", stderr.ErrAuthorization{Err: fmt.Errorf("account context is required"), Description: "organization access denied"}
	}
	catalog, err := permissions.DefaultCatalog()
	if err != nil {
		return nil, "", err
	}
	rows, revision, err := c.loadAssignmentCatalog(ctx, orgID, catalog)
	if err != nil {
		return nil, "", err
	}
	grants, err := c.LoadBindingGrants(ctx, orgID, accountID)
	if err != nil {
		return nil, "", err
	}
	views := make([]RoleDefinitionView, 0, len(rows))
	for _, row := range rows {
		if row.DeletedAt != 0 {
			continue
		}
		definition := row.RoleDefinition
		if json.Unmarshal(row.Permissions, &definition.Permissions) != nil || json.Unmarshal(row.Scopes, &definition.Scopes) != nil {
			continue
		}
		metadata, err := assignmentMetadata(catalog, definition, grants)
		if err != nil {
			return nil, "", err
		}
		metadata.CatalogRevision = revision
		views = append(views, RoleDefinitionView{RoleDefinition: definition, Assignment: metadata})
	}
	return views, revision, nil
}

func assignmentMetadata(catalog *permissions.Catalog, definition app.RoleDefinition, grants []*permissions.CompiledGrant) (RoleAssignmentMetadata, error) {
	metadata := RoleAssignmentMetadata{
		SupportedScopes: slices.Clone(definition.Scopes),
		Operations:      make([]permissions.OperationID, 0), Warnings: make([]string, 0),
		PermissionDetails: RolePermissionDetails{Bundles: make([]permissions.BundleDefinition, 0), Operations: make([]permissions.OperationDefinition, 0)},
		EligibilityBasis:  "role_grant_authority_only", ManagementAuthorizationRequired: true,
	}
	var standard roles.Role
	if definition.SystemKey != nil {
		if template, err := roles.Lookup(*definition.SystemKey); err == nil {
			standard = template
			if presentation, ok := standardRolePresentation[template.Key]; ok && definition.Managed && !definition.WorkloadOnly {
				metadata.Presentation = &RolePresentation{}
				if presentation.Grid != nil {
					grid := *presentation.Grid
					metadata.Presentation.Grid = &grid
				}
				if slices.Equal(definition.Permissions, template.Permissions) && slices.Equal(definition.Scopes, template.Scopes) {
					metadata.Presentation.Summary = presentation.Summary
					metadata.Presentation.Exclusions = slices.Clone(presentation.Exclusions)
				}
			}
		}
	}
	operations, expandErr := catalog.Expand(definition.Permissions...)
	if expandErr == nil {
		metadata.Operations = operations
		for _, operation := range catalog.Operations() {
			if slices.Contains(operations, operation.ID) {
				metadata.PermissionDetails.Operations = append(metadata.PermissionDetails.Operations, operation)
			}
		}
		bundles := catalog.Bundles()
		byRef := make(map[permissions.PermissionRef]permissions.BundleDefinition, len(bundles))
		for _, bundle := range bundles {
			byRef[bundle.ID.Ref()] = bundle
		}
		included := make(map[permissions.PermissionRef]bool)
		pending := slices.Clone(definition.Permissions)
		for len(pending) > 0 {
			ref := pending[0]
			pending = pending[1:]
			if included[ref] {
				continue
			}
			included[ref] = true
			if bundle, ok := byRef[ref]; ok {
				pending = append(pending, bundle.Members...)
			}
		}
		for _, bundle := range bundles {
			if included[bundle.ID.Ref()] {
				metadata.PermissionDetails.Bundles = append(metadata.PermissionDetails.Bundles, bundle)
			}
		}
	}
	if definition.ValidateIdentity() != nil || definition.Definition().Validate(catalog) != nil || expandErr != nil {
		metadata.Reason = "invalid_definition"
		metadata.Warnings = append(metadata.Warnings, "invalid_definition")
		return metadata, nil
	}
	if definition.WorkloadOnly {
		metadata.Reason = "workload_only"
		return metadata, nil
	}
	if !definition.Managed || definition.SystemKey == nil || standard.Key == "" {
		metadata.Reason = "standard_role_required"
		return metadata, nil
	}
	if !reflect.DeepEqual(definition.Definition(), standard) {
		metadata.Warnings = append(metadata.Warnings, "standard_definition_drift")
	}
	scope := permissions.BindingScope{Kind: definition.Scopes[0], ID: "*"}
	if scope.Kind == permissions.KindOrg {
		scope.ID = definition.OrgID
	}
	candidate, err := definition.Definition().Compile(catalog, definition.OrgID, scope)
	if err != nil {
		return metadata, err
	}
	if err := RequireGrantAuthority(catalog, definition.OrgID, candidate, grants); err != nil {
		var denied stderr.ErrAuthorization
		if !errors.As(err, &denied) {
			return metadata, err
		}
		metadata.Reason = "insufficient_grant_authority"
		return metadata, nil
	}
	metadata.Eligible, metadata.Reason = true, "eligible"
	return metadata, nil
}
