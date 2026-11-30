package registration

import (
	"context"
	"errors"
	"net"
	"net/http"
)

// Code identifies a local, sanitized failure category, never an upstream field.
type Code string

const (
	CodeFailed                 Code = "registration_failed"
	CodeInternal               Code = "registration_internal"
	CodeInvalidTransaction     Code = "registration_transaction_invalid"
	CodeInvalidLandingURL      Code = "registration_url_invalid"
	CodeWrongHost              Code = "registration_url_wrong_host"
	CodeUnsupportedMarketplace Code = "registration_marketplace_unsupported"
	CodeMarketplaceMismatch    Code = "registration_marketplace_mismatch"
	CodeWrongPath              Code = "registration_url_wrong_path"
	CodeMissingCode            Code = "registration_url_missing_code"
	CodeDuplicateParameter     Code = "registration_url_duplicate_parameter"
	CodeTimeout                Code = "registration_timeout"
	CodeCanceled               Code = "registration_canceled"
	CodeNetwork                Code = "registration_network"
	CodeRedirect               Code = "registration_redirect"
	CodeUpstreamRejected       Code = "registration_upstream_rejected"
	CodeMalformedResponse      Code = "registration_response_malformed"
	CodeOversizedResponse      Code = "registration_response_too_large"
	CodeAmazonError            Code = "registration_amazon_error"
	CodeMissingCredentials     Code = "registration_credentials_missing"
	CodeInvalidPrivateKey      Code = "registration_private_key_invalid"
)

// UpstreamReason is a closed set of sanitized reported-code labels, not diagnoses.
type UpstreamReason string

const (
	ReasonUnknown            UpstreamReason = "unknown"
	ReasonAmazonInvalidToken UpstreamReason = "amazon_invalid_token"
)

func oauthReason(reason UpstreamReason) UpstreamReason {
	switch reason {
	case "invalid_grant", "invalid_client", "invalid_request", "invalid_scope", "unauthorized_client", "unsupported_grant_type", "access_denied":
		return reason
	default:
		return ReasonUnknown
	}
}

func safeReason(reason UpstreamReason) UpstreamReason {
	if reason == ReasonAmazonInvalidToken {
		return reason
	}
	return oauthReason(reason)
}

// Error contains only a local category and, optionally, an upstream HTTP status.
// It deliberately retains no underlying error, URL, body, headers or credentials.
// Use errors.As to inspect it, or PublicError to safely handle arbitrary errors.
type Error struct {
	code           Code
	upstreamStatus int
	upstreamReason UpstreamReason
}

// UpstreamReason returns an allowlisted reported code, not a diagnosis.
func (e *Error) UpstreamReason() UpstreamReason {
	if e == nil {
		return ReasonUnknown
	}
	return safeReason(e.upstreamReason)
}

func failure(code Code) *Error { return &Error{code: code} }

func (e *Error) Code() Code {
	if e == nil {
		return CodeFailed
	}
	switch e.code {
	case CodeInternal, CodeInvalidTransaction, CodeInvalidLandingURL, CodeWrongHost,
		CodeUnsupportedMarketplace, CodeMarketplaceMismatch, CodeWrongPath, CodeMissingCode, CodeDuplicateParameter,
		CodeTimeout, CodeCanceled, CodeNetwork, CodeRedirect, CodeUpstreamRejected,
		CodeMalformedResponse, CodeOversizedResponse, CodeAmazonError,
		CodeMissingCredentials, CodeInvalidPrivateKey:
		return e.code
	default:
		return CodeFailed
	}
}

// UpstreamHTTPStatus returns a safe numeric status, or zero when unavailable.
func (e *Error) UpstreamHTTPStatus() int {
	if e != nil && e.upstreamStatus >= 100 && e.upstreamStatus <= 599 {
		return e.upstreamStatus
	}
	return 0
}

// HTTPStatus is the suggested local API status, not Amazon's status.
func (e *Error) HTTPStatus() int {
	switch e.Code() {
	case CodeInvalidTransaction, CodeInvalidLandingURL, CodeWrongHost, CodeUnsupportedMarketplace, CodeMarketplaceMismatch,
		CodeWrongPath, CodeMissingCode, CodeDuplicateParameter:
		return http.StatusBadRequest
	case CodeTimeout:
		return http.StatusGatewayTimeout
	case CodeCanceled:
		return http.StatusRequestTimeout
	case CodeInternal:
		return http.StatusInternalServerError
	default:
		return http.StatusBadGateway
	}
}

// PublicMessage provides actionable guidance without incorporating external text.
// Completion consumes the caller's transaction, even when URL validation fails.
func (e *Error) PublicMessage() string {
	message := "Experimental registration failed for an unknown reason."
	switch e.Code() {
	case CodeInternal:
		message = "Unable to prepare the experimental registration request."
	case CodeInvalidTransaction:
		message = "The registration transaction is invalid or expired."
	case CodeInvalidLandingURL:
		message = "Paste the complete HTTPS /ap/maplanding URL for the marketplace selected at Start (Amazon.de Germany or Amazon.com US), without a fragment or user information."
	case CodeWrongHost:
		message = "Use the exact landing host for the marketplace selected at Start: www.amazon.de for Germany or www.amazon.com for US, with HTTPS and /ap/maplanding and no port."
	case CodeUnsupportedMarketplace:
		message = "Only Amazon.de (Germany, de) and Amazon.com (US, us) are supported. Select a supported marketplace before starting."
	case CodeMarketplaceMismatch:
		message = "The landing URL is for a different marketplace than the one selected at Start. Germany requires https://www.amazon.de/ap/maplanding; US requires https://www.amazon.com/ap/maplanding. Select the correct marketplace and start a new sign-in."
	case CodeWrongPath:
		message = "The pasted URL is not the final landing page. Finish sign-in for the selected marketplace and copy the complete HTTPS /ap/maplanding URL from www.amazon.de (Germany) or www.amazon.com (US)."
	case CodeMissingCode:
		message = "The landing URL has no authorization code. Finish Amazon sign-in and copy the complete final URL, including its query string."
	case CodeDuplicateParameter:
		message = "The landing URL contains repeated query parameters. Copy the complete final Amazon landing URL only once, without combining URLs."
	case CodeTimeout:
		message = "The request to Amazon timed out. Check network connectivity."
	case CodeCanceled:
		message = "The registration request was canceled before completion."
	case CodeNetwork:
		message = "Unable to communicate with Amazon. Check network connectivity, DNS and TLS access."
	case CodeRedirect:
		message = "Amazon redirected the registration request; redirects are not permitted by this experimental flow."
	case CodeUpstreamRejected:
		message = "Amazon did not return the expected successful registration HTTP status. The experimental device profile or authorization may not be accepted."
	case CodeMalformedResponse:
		message = "Amazon returned an invalid registration response rather than the expected JSON."
	case CodeOversizedResponse:
		message = "Amazon's registration response exceeded the safety size limit."
	case CodeAmazonError:
		message = "Amazon returned a registration error. The experimental device profile or authorization may not be accepted."
	case CodeMissingCredentials:
		message = "Amazon's response did not include the required native device token and private key; usable credentials were not established locally."
	case CodeInvalidPrivateKey:
		message = "Amazon's response included an invalid native device private key; the credentials were not saved."
	}
	switch e.Code() {
	case CodeFailed, CodeTimeout, CodeCanceled, CodeNetwork, CodeRedirect, CodeUpstreamRejected, CodeAmazonError,
		CodeMalformedResponse, CodeOversizedResponse, CodeMissingCredentials, CodeInvalidPrivateKey:
		message += " A remote device may already have been registered; check Amazon account device management before retrying."
	}
	return message + " Begin again to retry with a new sign-in."
}

func (e *Error) Error() string    { return e.PublicMessage() }
func (e *Error) String() string   { return e.PublicMessage() }
func (e *Error) GoString() string { return e.PublicMessage() }

// PublicError extracts a sanitized typed error even through wrapping. Unknown
// errors are never reflected or retained. Upstream reasons are re-allowlisted.
func PublicError(err error) *Error {
	var typed *Error
	if errors.As(err, &typed) && typed != nil {
		return &Error{code: typed.Code(), upstreamStatus: typed.UpstreamHTTPStatus(), upstreamReason: typed.UpstreamReason()}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return failure(CodeTimeout)
	}
	if errors.Is(err, context.Canceled) {
		return failure(CodeCanceled)
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return failure(CodeTimeout)
	}
	return failure(CodeFailed)
}

func requestFailure(ctx context.Context, err error) *Error {
	if ctx.Err() != nil {
		return PublicError(ctx.Err())
	}
	e := PublicError(err)
	if e.Code() == CodeFailed {
		return failure(CodeNetwork)
	}
	return e
}
