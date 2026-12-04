package service

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	applookup "github.com/nuonco/nuon/services/ctl-api/internal/app/apps/lookup"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/db/scopes"
)

type AppVCSConnection struct {
	ID                string `json:"id"`
	GithubAccountName string `json:"github_account_name"`
	Status            string `json:"status,omitempty"`
}

type AppVCSConnectionRepo struct {
	Name          string `json:"name"`
	FullName      string `json:"full_name"`
	Private       bool   `json:"private"`
	DefaultBranch string `json:"default_branch"`
}

type AppVCSConnectionReposResponse struct {
	Repositories []AppVCSConnectionRepo `json:"repositories"`
}

func (s *service) appTarget(ctx *gin.Context) (permissions.Target, error) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		return permissions.Target{}, err
	}
	a, err := applookup.ByRef(ctx.Request.Context(), s.db, orgID, ctx.Param("app_id"))
	if err != nil {
		return permissions.Target{}, err
	}
	cctx.SetResolvedAppGinContext(ctx, a.ID, a)
	return applookup.Target(a), nil
}

// @ID						GetAppVCSConnections
// @Summary				list vcs connections an app can use
// @Description			Lists the org VCS connections available for configuring this app's sources.
// @Param					app_id	path	string	true	"app ID"
// @Param					offset	query	int		false	"offset of results to return"	Default(0)
// @Param					limit	query	int		false	"limit of results to return"	Default(10)
// @Param					page	query	int		false	"page number of results to return"	Default(0)
// @Tags					vcs
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{array}		AppVCSConnection
// @Router					/v1/apps/{app_id}/vcs-connections [get]
func (s *service) GetAppVCSConnections(ctx *gin.Context) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	var conns []app.VCSConnection
	if err := s.db.WithContext(ctx).Scopes(scopes.WithOffsetPagination).
		Where(app.VCSConnection{OrgID: orgID}).Order("created_at, id").Find(&conns).Error; err != nil {
		ctx.Error(fmt.Errorf("unable to get vcs connections: %w", err))
		return
	}
	conns, err = db.HandlePaginatedResponse(ctx, conns)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to handle paginated response: %w", err))
		return
	}
	resp := make([]AppVCSConnection, len(conns))
	for i, conn := range conns {
		resp[i] = AppVCSConnection{ID: conn.ID, GithubAccountName: conn.GithubAccountName}
		if conn.Status != nil {
			resp[i].Status = string(conn.Status.Status)
		}
	}
	ctx.JSON(http.StatusOK, resp)
}

// @ID						GetAppVCSConnectionRepos
// @Summary				list repositories an app can use from a vcs connection
// @Description			Lists repositories of an org VCS connection for configuring this app's sources.
// @Param					app_id			path	string	true	"app ID"
// @Param					connection_id	path	string	true	"connection ID"
// @Tags					vcs
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{object}	AppVCSConnectionReposResponse
// @Router					/v1/apps/{app_id}/vcs-connections/{connection_id}/repos [get]
func (s *service) GetAppVCSConnectionRepos(ctx *gin.Context) {
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	vcsConn, err := s.getConnection(ctx, orgID, ctx.Param("connection_id"))
	if err != nil {
		ctx.Error(fmt.Errorf("unable to get org vcs connection: %w", err))
		return
	}
	repos, err := s.ghClient.ListInstallationRepos(ctx, vcsConn)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to list repositories: %w", err))
		return
	}
	resp := AppVCSConnectionReposResponse{Repositories: make([]AppVCSConnectionRepo, len(repos))}
	for i, r := range repos {
		resp.Repositories[i] = AppVCSConnectionRepo{
			Name: r.GetName(), FullName: r.GetFullName(), Private: r.GetPrivate(), DefaultBranch: r.GetDefaultBranch(),
		}
	}
	ctx.JSON(http.StatusOK, resp)
}

// @ID						GetAppVCSConnectionRepoBranches
// @Summary				list branches of a repository an app can use
// @Description			Lists branches of a repository owned by the VCS connection's GitHub account.
// @Param					app_id			path	string	true	"app ID"
// @Param					connection_id	path	string	true	"connection ID"
// @Param					owner			query	string	true	"repository owner"
// @Param					repo			query	string	true	"repository name"
// @Tags					vcs
// @Produce				json
// @Security				APIKey
// @Security				OrgID
// @Failure				400	{object}	stderr.ErrResponse
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				403	{object}	stderr.ErrResponse
// @Failure				404	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Success				200	{array}		Branch
// @Router					/v1/apps/{app_id}/vcs-connections/{connection_id}/branches [get]
func (s *service) GetAppVCSConnectionRepoBranches(ctx *gin.Context) {
	owner, repo := ctx.Query("owner"), ctx.Query("repo")
	if owner == "" || repo == "" {
		ctx.Error(stderr.NewInvalidRequest(fmt.Errorf("owner and repo query parameters are required")))
		return
	}
	orgID, err := cctx.OrgIDFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	vcsConn, err := s.getConnection(ctx, orgID, ctx.Param("connection_id"))
	if err != nil {
		ctx.Error(fmt.Errorf("unable to get org vcs connection: %w", err))
		return
	}
	if !strings.EqualFold(vcsConn.GithubAccountName, owner) {
		ctx.Error(stderr.ErrUser{
			Err:         fmt.Errorf("repository owner %s does not match vcs connection account %s", owner, vcsConn.GithubAccountName),
			Description: fmt.Sprintf("%s/%s is not owned by the %s GitHub connection", owner, repo, vcsConn.GithubAccountName),
		})
		return
	}
	branches, err := s.listBranches(ctx, vcsConn, owner, repo)
	if err != nil {
		ctx.Error(fmt.Errorf("unable to list branches: %w", err))
		return
	}
	ctx.JSON(http.StatusOK, branches)
}
