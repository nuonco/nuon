package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

const accountsPerPage = 8

func (s *service) Accounts(c *gin.Context) {
	ctx := c.Request.Context()
	search := c.Query("search")
	filter := c.Query("filter")
	page := getPageFromQuery(c)

	accounts, totalPages, err := s.getAccounts(ctx, search, filter, page)
	if err != nil {
		s.l.Error("failed to get accounts", zap.Error(err))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Failed to fetch accounts"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"accounts":    accounts,
		"page":        page,
		"total_pages": totalPages,
	})
}

func (s *service) getAccounts(ctx context.Context, search string, filter string, page int) ([]*app.Account, int, error) {
	var accounts []*app.Account
	var totalCount int64

	// Build base query
	query := s.readDB().WithContext(ctx).
		Model(&app.Account{}).
		Where("account_type IN ?", []app.AccountType{app.AccountTypeAuth0, app.AccountTypeAuth})

	// Apply account type filter
	switch filter {
	case "nuon":
		query = query.Where("email LIKE ?", "%@nuon.co")
	case "user":
		query = query.Where("email NOT LIKE ?", "%@nuon.co")
		// "all" or empty = no additional filter
	}

	// Apply search filter if provided
	if search != "" {
		search = strings.TrimSpace(search)
		query = query.Where(
			"email ILIKE ? OR id = ?",
			"%"+search+"%",
			search,
		)
	}

	// Get total count for pagination
	if err := query.Count(&totalCount).Error; err != nil {
		return nil, 0, fmt.Errorf("unable to count accounts: %w", err)
	}

	// Calculate total pages
	totalPages := int(math.Ceil(float64(totalCount) / float64(accountsPerPage)))
	if totalPages == 0 {
		totalPages = 1
	}

	// Calculate offset
	offset := (page - 1) * accountsPerPage

	// Get paginated results
	res := query.
		Order("created_at desc").
		Limit(accountsPerPage).
		Offset(offset).
		Find(&accounts)

	if res.Error != nil {
		return nil, 0, fmt.Errorf("unable to get accounts: %w", res.Error)
	}
	for _, acct := range accounts {
		if err := s.loadAccountBindings(ctx, acct); err != nil {
			return nil, 0, err
		}
	}

	return accounts, totalPages, nil
}

func (s *service) loadAccountBindings(ctx context.Context, acct *app.Account) error {
	acct.RoleBindings = []app.RoleBinding{}
	if err := s.readDB().WithContext(ctx).Where(app.RoleBinding{
		PrincipalType: app.BindingPrincipalAccount, PrincipalID: acct.ID,
	}).Order("org_id, created_at, id").Find(&acct.RoleBindings).Error; err != nil {
		return err
	}
	for i := range acct.RoleBindings {
		binding := &acct.RoleBindings[i]
		role, err := binding.ResolveRoleIdentity(s.readDB().WithContext(ctx))
		if errors.Is(err, app.ErrInvalidRoleBinding) || errors.Is(err, gorm.ErrRecordNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		binding.Role = role
	}
	return nil
}
