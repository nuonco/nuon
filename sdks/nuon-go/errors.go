package nuon

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/nuonco/nuon/sdks/nuon-go/models"
)

type stderrResponse interface {
	error
	IsCode(int) bool
	IsServerError() bool
	GetPayload() *models.StderrErrResponse
}

type accessErrorResponse interface {
	error
	Code() int
	IsSuccess() bool
	IsRedirect() bool
	IsClientError() bool
	IsCode(int) bool
	IsServerError() bool
	GetPayload() *models.ServiceAccessErrorResponse
}

type accessAPIError struct {
	accessErrorResponse
}

func wrapAccessError(err error) error {
	var accessErr accessErrorResponse
	if errors.As(err, &accessErr) {
		return &accessAPIError{accessErrorResponse: accessErr}
	}
	return err
}

func (e *accessAPIError) GetPayload() *models.StderrErrResponse {
	payload := e.accessErrorResponse.GetPayload()
	if payload == nil {
		return &models.StderrErrResponse{}
	}
	return &models.StderrErrResponse{
		Error: payload.Error, Description: payload.Description, UserError: payload.UserError,
		Code: payload.Code, BindingIndex: payload.BindingIndex, RequiredPermission: string(payload.RequiredPermission), Authorization: payload.Authorization,
	}
}

func (e *accessAPIError) Unwrap() error {
	return e.accessErrorResponse
}

// httpAPIError is a simple error type for hand-written SDK methods that
// satisfies the stderrResponse interface so IsNotFound/IsForbidden/etc work.
type httpAPIError struct {
	statusCode int
	body       string
	payload    *models.StderrErrResponse
}

func (e *httpAPIError) Error() string {
	return fmt.Sprintf("unexpected status code %d: %s", e.statusCode, e.body)
}

func (e *httpAPIError) IsCode(code int) bool {
	return e.statusCode == code
}

func (e *httpAPIError) IsServerError() bool {
	return e.statusCode >= 500
}

func (e *httpAPIError) GetPayload() *models.StderrErrResponse {
	if e.payload != nil {
		return e.payload
	}
	return &models.StderrErrResponse{
		Error:       e.body,
		Description: fmt.Sprintf("HTTP %d", e.statusCode),
	}
}

func newHTTPAPIError(statusCode int, body string) error {
	payload := new(models.StderrErrResponse)
	if err := json.Unmarshal([]byte(body), payload); err != nil {
		payload = nil
	}

	return &httpAPIError{
		statusCode: statusCode,
		body:       body,
		payload:    payload,
	}
}

type cliConfigHTTPError struct {
	httpAPIError
	message string
}

func (e *cliConfigHTTPError) Error() string {
	return e.message
}

func newCLIConfigHTTPError(statusCode int, body []byte) error {
	message := cliConfigStatusMessage(statusCode)
	payload := new(models.StderrErrResponse)
	if err := json.Unmarshal(body, payload); err == nil && (payload.Description != "" || payload.Error != "" || payload.UserError) {
		return &cliConfigHTTPError{
			httpAPIError: httpAPIError{
				statusCode: statusCode,
				body:       string(body),
				payload:    payload,
			},
			message: message,
		}
	}

	return &cliConfigHTTPError{
		httpAPIError: httpAPIError{
			statusCode: statusCode,
			body:       string(body),
			payload: &models.StderrErrResponse{
				Description: message,
				Error:       http.StatusText(statusCode),
			},
		},
		message: message,
	}
}

func cliConfigStatusMessage(statusCode int) string {
	return fmt.Sprintf("Failed to retrieve cli-config. Request return %d", statusCode)
}

func ToErrorResponse(err error) (*models.StderrErrResponse, bool) {
	var response stderrResponse
	if !errors.As(err, &response) {
		return nil, false
	}
	payload := response.GetPayload()
	return payload, payload != nil
}

// ToUserError returns the error as a user error if possible
func ToUserError(inputErr error) (*models.StderrErrResponse, bool) {
	payload, ok := ToErrorResponse(inputErr)
	if !ok || !payload.UserError {
		return nil, false
	}

	return payload, true
}

func IsUnauthorized(err error) bool {
	var stderr stderrResponse
	if !errors.As(err, &stderr) {
		return false
	}

	return stderr.IsCode(401)
}

func IsForbidden(err error) bool {
	var stderr stderrResponse
	if !errors.As(err, &stderr) {
		return false
	}

	return stderr.IsCode(403)
}

func IsNotFound(err error) bool {
	var stderr stderrResponse
	if !errors.As(err, &stderr) {
		return false
	}

	return stderr.IsCode(404)
}

// IsMissingRoute reports whether err is a 404 without a JSON error body, which
// is how a control plane that predates an endpoint responds to it.
func IsMissingRoute(err error) bool {
	var apiErr *httpAPIError
	if !errors.As(err, &apiErr) {
		return false
	}
	return apiErr.statusCode == http.StatusNotFound && apiErr.payload == nil
}

func IsBadRequest(err error) bool {
	var stderr stderrResponse
	if !errors.As(err, &stderr) {
		return false
	}

	return stderr.IsCode(400)
}

func IsServerError(err error) bool {
	var stderr stderrResponse
	if !errors.As(err, &stderr) {
		return false
	}

	return stderr.IsServerError()
}

// ToAPIError extracts a user-friendly error message from any API error response.
// Unlike ToUserError, this returns a message for all API errors, not just user errors.
// Returns the description if available, otherwise the error field, otherwise empty string and false.
func ToAPIError(inputErr error) (string, bool) {
	payload, ok := ToErrorResponse(inputErr)
	if !ok {
		return "", false
	}

	if payload.Description != "" {
		return payload.Description, true
	}
	if payload.Error != "" {
		return payload.Error, true
	}

	return "", false
}
