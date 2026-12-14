package account

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/nuonco/nuon/pkg/shortid/domains"
	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

var ErrJobClaimConflict = errors.New("job is not available")

// lockAccount keeps the account from being deleted or having its credentials
// revoked while a credential is issued. KEY SHARE conflicts only with the FOR
// UPDATE that revocation and deletion take, so concurrent issuance does not wait.
func lockAccount(tx *gorm.DB, accountID string) error {
	if accountID == "" {
		return fmt.Errorf("account ID is required")
	}
	return tx.Select("id").Clauses(clause.Locking{Strength: "KEY SHARE"}).Where(app.Account{ID: accountID}).Take(&app.Account{}).Error
}

func (c *Client) insertToken(ctx context.Context, token *app.Token) (*app.Token, error) {
	ctx = cctx.Snapshot(ctx)
	err := c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if token.OrgID != "" {
			if err := lockOrg(tx, token.OrgID); err != nil {
				return err
			}
		}
		if err := lockAccount(tx, token.AccountID); err != nil {
			return err
		}
		token.Token = domains.NewUserTokenID()
		return tx.Create(token).Error
	})
	if err != nil {
		return nil, err
	}
	return token, nil
}

type SessionTokenRequest struct {
	AccountID     string
	Issuer        string
	TTL           time.Duration
	SourceTokenID string
}

func (c *Client) IssueSessionToken(ctx context.Context, req SessionTokenRequest) (*app.Token, error) {
	return c.issueAuthToken(ctx, req, app.TokenTypeNuon, "")
}

func (c *Client) IssueOAuthAccessToken(ctx context.Context, req SessionTokenRequest, role string) (*app.Token, error) {
	return c.issueAuthToken(ctx, req, app.TokenTypeOAuth, role)
}

func (c *Client) issueAuthToken(ctx context.Context, req SessionTokenRequest, tokenType app.TokenType, role string) (*app.Token, error) {
	ctx = cctx.Snapshot(ctx)
	var token *app.Token
	err := c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := LockGrantSource(tx, req.AccountID, req.SourceTokenID, true); err != nil {
			return err
		}
		now := time.Now()
		value := &app.Token{AccountID: req.AccountID, CreatedByID: req.AccountID, TokenType: tokenType,
			Issuer: req.Issuer, IssuedAt: now, ExpiresAt: now.Add(req.TTL), Role: role}
		if req.SourceTokenID != "" {
			value.SourceType, value.SourceID = app.TokenSourceTypeToken, req.SourceTokenID
		}
		var err error
		token, err = c.withDB(tx).insertToken(ctx, value)
		return err
	})
	return token, err
}

func LockGrantSource(tx *gorm.DB, accountID, tokenID string, historical bool) error {
	if err := lockAccount(tx, accountID); err != nil {
		return err
	}
	if tokenID == "" {
		return nil
	}
	if historical {
		tx = tx.Unscoped()
	}
	return tx.Select("id").Clauses(clause.Locking{Strength: "SHARE"}).Where(app.Token{ID: tokenID}).Take(&app.Token{}).Error
}

type StaticTokenRequest struct {
	AccountID   string
	OrgID       string
	CreatedByID string
	Name        string
	Role        app.RoleType
	Duration    time.Duration
	Invalidate  bool
}

func (c *Client) CreateDedicatedStaticToken(ctx context.Context, req StaticTokenRequest) (*app.Token, error) {
	ctx = cctx.Snapshot(ctx)
	var token *app.Token
	err := c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		client := c.withDB(tx)
		acct, err := client.createDedicatedTokenAccount(ctx, req)
		if err != nil {
			return err
		}
		req.AccountID = acct.ID
		token, err = client.IssueStaticToken(ctx, req)
		return err
	})
	return token, err
}

func DedicatedTokenSubjectPrefix(orgID string) string {
	return orgID + "-token-"
}

func (c *Client) IssueStaticToken(ctx context.Context, req StaticTokenRequest) (*app.Token, error) {
	ctx = cctx.Snapshot(ctx)
	var token *app.Token
	err := c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if req.OrgID != "" {
			if err := lockOrg(tx, req.OrgID); err != nil {
				return err
			}
		}
		// Invalidating revokes under FOR UPDATE, so take it before any weaker lock.
		if req.Invalidate {
			if err := revokeAccountCredentials(tx, req.AccountID); err != nil {
				return err
			}
		} else if err := lockAccount(tx, req.AccountID); err != nil {
			return err
		}
		now := time.Now()
		var err error
		token, err = c.withDB(tx).insertToken(ctx, &app.Token{
			AccountID: req.AccountID, CreatedByID: req.CreatedByID, Name: req.Name, Role: string(req.Role), OrgID: req.OrgID,
			TokenType: app.TokenTypeStatic, Issuer: req.AccountID, IssuedAt: now, ExpiresAt: now.Add(req.Duration),
		})
		return err
	})
	return token, err
}

func (c *Client) IssueCustomerStaticToken(ctx context.Context, req StaticTokenRequest) (*app.Token, error) {
	ctx = cctx.Snapshot(ctx)
	var token *app.Token
	err := c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		client := c.withDB(tx)
		if err := client.lockManagementCaller(ctx, req.OrgID, req.AccountID); err != nil {
			return err
		}
		if err := client.authzClient.RequireOrgOperation(ctx, req.OrgID, permissions.TokenCreate); err != nil {
			return err
		}
		var acct app.Account
		if err := tx.Select("id", "account_type").Where(app.Account{ID: req.AccountID}).Take(&acct).Error; err != nil {
			return err
		}
		if acct.AccountType != app.AccountTypeService {
			return stderr.ErrNotFound{Err: gorm.ErrRecordNotFound}
		}
		var foreign int64
		if err := tx.Model(&app.RoleBinding{}).Where(app.RoleBinding{PrincipalType: app.BindingPrincipalAccount, PrincipalID: req.AccountID}).
			Not(app.RoleBinding{OrgID: req.OrgID}).Count(&foreign).Error; err != nil {
			return err
		}
		if foreign != 0 {
			return stderr.ErrAuthorization{Err: fmt.Errorf("service account has bindings outside the selected org"), Description: "service account not found for this org"}
		}
		var managed app.ManagedServiceAccount
		err := tx.Where(app.ManagedServiceAccount{AccountID: req.AccountID}).Take(&managed).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err == nil && managed.OrgID != req.OrgID {
			return stderr.ErrAuthorization{Err: fmt.Errorf("managed service account belongs to another organization"), Description: "service account not found for this org"}
		}
		grants, err := client.authzClient.LoadBindingGrants(ctx, req.OrgID, req.AccountID)
		if err != nil {
			return err
		}
		if len(grants) == 0 {
			return stderr.ErrNotFound{Err: gorm.ErrRecordNotFound}
		}
		token, err = client.IssueStaticToken(ctx, req)
		return err
	})
	return token, err
}

func (c *Client) IssueFederatedToken(ctx context.Context, verified *app.OIDCTrustPolicy) (*app.Token, error) {
	ctx = cctx.Snapshot(ctx)
	var token *app.Token
	err := c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockOrg(tx, verified.OrgID); err != nil {
			return err
		}
		if err := lockAccount(tx, verified.ServiceAccountID); err != nil {
			return err
		}
		var policy app.OIDCTrustPolicy
		if err := tx.Clauses(clause.Locking{Strength: "SHARE"}).Where(app.OIDCTrustPolicy{ID: verified.ID}).Take(&policy).Error; err != nil {
			return err
		}
		if !policy.Enabled || policy.ServiceAccountID != verified.ServiceAccountID || policy.OrgID != verified.OrgID ||
			policy.IssuerURL != verified.IssuerURL || policy.Audience != verified.Audience || !reflect.DeepEqual(policy.ClaimConditions, verified.ClaimConditions) ||
			policy.Role != verified.Role || policy.TokenDurationSeconds != verified.TokenDurationSeconds {
			return fmt.Errorf("trust policy changed during exchange")
		}
		duration := policy.TokenDurationSeconds
		if duration <= 0 {
			duration = app.OIDCTrustPolicyDefaultTokenDuration
		}
		if duration > app.OIDCTrustPolicyMaxTokenDuration {
			duration = app.OIDCTrustPolicyMaxTokenDuration
		}
		now := time.Now()
		var err error
		token, err = c.withDB(tx).insertToken(ctx, &app.Token{
			AccountID: policy.ServiceAccountID, CreatedByID: policy.ServiceAccountID, Name: policy.Name, Role: policy.Role,
			OrgID: policy.OrgID, TokenType: app.TokenTypeFederated, Issuer: policy.IssuerURL, IssuedAt: now,
			ExpiresAt: now.Add(time.Duration(duration) * time.Second), SourceType: app.TokenSourceTypeOIDCTrustPolicy, SourceID: policy.ID,
		})
		return err
	})
	return token, err
}

// IssueControlPlaneJobToken issues the only credential an isolated build
// executor holds: its job's token. Earlier tokens for the job are revoked, so a
// redispatched execution leaves no older executor able to report.
func (c *Client) IssueControlPlaneJobToken(ctx context.Context, orgID, jobID string, ttl time.Duration) (*app.Token, error) {
	ctx = cctx.Snapshot(ctx)
	if orgID == "" || jobID == "" {
		return nil, fmt.Errorf("org and job IDs are required")
	}
	if ttl <= 0 {
		return nil, fmt.Errorf("token TTL must be positive")
	}
	var token *app.Token
	err := c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockOrg(tx, orgID); err != nil {
			return err
		}
		var job app.RunnerJob
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where(app.RunnerJob{ID: jobID, OrgID: orgID, Executor: app.RunnerJobExecutorControlPlane}).
			Take(&job).Error; err != nil {
			return err
		}
		if job.RunnerID != "" || job.Status != app.RunnerJobStatusInProgress {
			return ErrJobClaimConflict
		}
		client := c.withDB(tx)
		acct, err := client.findAccountIdentity(ctx, ServiceAccountEmail(job.ID))
		if err != nil {
			return fmt.Errorf("job service account not provisioned: %w", err)
		}
		if _, err := client.revokeTokens(ctx, tx.Where(app.Token{AccountID: acct.ID, SourceType: app.TokenSourceTypeRunnerJob, SourceID: job.ID})); err != nil {
			return err
		}
		token, err = client.IssueToken(ctx, acct.ID, ttl, IssueTokenRequest{OrgID: orgID, SourceType: app.TokenSourceTypeRunnerJob, SourceID: job.ID})
		return err
	})
	return token, err
}

// RevokeControlPlaneJobTokens revokes every token issued to a control-plane
// job's executor.
func (c *Client) RevokeControlPlaneJobTokens(ctx context.Context, jobID string) error {
	if jobID == "" {
		return fmt.Errorf("job ID is required")
	}
	acct, err := c.findAccountIdentity(ctx, ServiceAccountEmail(jobID))
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	_, err = c.revokeTokens(ctx, c.db.Where(app.Token{AccountID: acct.ID, SourceType: app.TokenSourceTypeRunnerJob, SourceID: jobID}))
	return err
}

func (c *Client) ClaimRunnerJobToken(ctx context.Context, orgID, runnerID, jobID string) (*app.Token, error) {
	ctx = cctx.Snapshot(ctx)
	if orgID == "" || runnerID == "" || jobID == "" {
		return nil, fmt.Errorf("org, runner and job IDs are required")
	}
	var token *app.Token
	err := c.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The job row lock serializes claims for one job; the org lock orders this
		// before org cleanup, which locks the org before its jobs.
		if err := lockOrg(tx, orgID); err != nil {
			return err
		}
		var job app.RunnerJob
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(app.RunnerJob{ID: jobID, RunnerID: runnerID, OrgID: orgID}).Take(&job).Error; err != nil {
			return err
		}
		if job.Status != app.RunnerJobStatusAvailable {
			return ErrJobClaimConflict
		}
		client := c.withDB(tx)
		acct, err := client.findAccountIdentity(ctx, ServiceAccountEmail(job.ID))
		if err != nil {
			return fmt.Errorf("job service account not provisioned: %w", err)
		}
		var existing int64
		if err := tx.Model(&app.Token{}).Where(app.Token{AccountID: acct.ID, SourceType: app.TokenSourceTypeRunnerJob, SourceID: job.ID}).Where("expires_at > ?", time.Now()).Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			return ErrJobClaimConflict
		}
		token, err = client.IssueToken(ctx, acct.ID, 6*time.Hour, IssueTokenRequest{OrgID: orgID, SourceType: app.TokenSourceTypeRunnerJob, SourceID: job.ID})
		return err
	})
	return token, err
}
