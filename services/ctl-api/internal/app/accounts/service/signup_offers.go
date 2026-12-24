package service

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/cctx"
)

// @ID						GetSignupOffers
// @Summary				List orgs the current account can join
// @Description			Offers created when the account signed up under the deployment's self-signup policy. An offer grants no access until it is accepted.
// @Tags					accounts
// @Produce				json
// @Security				APIKey
// @Success				200	{array}		account.SignupOffer
// @Failure				401	{object}	stderr.ErrResponse
// @Failure				500	{object}	stderr.ErrResponse
// @Router					/v1/account/signup-offers [GET]
func (s *service) GetSignupOffers(ctx *gin.Context) {
	acct, err := cctx.AccountFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	offers, err := s.acctClient.ListSignupOffers(ctx, acct)
	if err != nil {
		ctx.Error(err)
		return
	}
	ctx.JSON(http.StatusOK, offers)
}

// @ID						AcceptSignupOffer
// @Summary				Join an org by accepting a signup offer
// @Description			Grants the role configured by the deployment's self-signup policy. Accepting the same offer again changes nothing.
// @Tags					accounts
// @Produce				json
// @Security				APIKey
// @Param					offer_id	path		string	true	"Signup offer ID"
// @Success				200			{object}	app.OrgSignupOffer
// @Failure				401			{object}	stderr.ErrResponse
// @Failure				404			{object}	stderr.ErrResponse
// @Failure				409			{object}	account.AccessErrorResponse
// @Failure				500			{object}	stderr.ErrResponse
// @Router					/v1/account/signup-offers/{offer_id}/accept [POST]
func (s *service) AcceptSignupOffer(ctx *gin.Context) {
	acct, err := cctx.AccountFromContext(ctx)
	if err != nil {
		ctx.Error(err)
		return
	}
	offer, err := s.acctClient.AcceptSignupOffer(ctx, ctx.Param("offer_id"), acct)
	if err != nil {
		s.accountAccessError(ctx, err)
		return
	}
	ctx.JSON(http.StatusOK, offer)
}
