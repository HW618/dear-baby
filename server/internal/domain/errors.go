package domain

import "net/http"

// AppError represents a structured domain/API error mapped to OpenAPI ErrorResponse.
type AppError struct {
	HTTPStatus int
	Code       string
	Message    string
	Details    map[string]any
}

func (e *AppError) Error() string {
	return e.Code + ": " + e.Message
}

// NewAppError creates an AppError with optional details.
func NewAppError(status int, code, message string, details ...map[string]any) *AppError {
	var d map[string]any
	if len(details) > 0 {
		d = details[0]
	}
	return &AppError{
		HTTPStatus: status,
		Code:       code,
		Message:    message,
		Details:    d,
	}
}

func ErrBadRequest(msg string) *AppError {
	return NewAppError(http.StatusBadRequest, ErrCodeInvalidArgument, msg)
}

func ErrValidation(msg string, details ...map[string]any) *AppError {
	return NewAppError(http.StatusBadRequest, ErrCodeValidation, msg, details...)
}

func ErrUnauthorized(msg string) *AppError {
	return NewAppError(http.StatusUnauthorized, ErrCodeUnauthorized, msg)
}

func ErrForbidden(msg string) *AppError {
	return NewAppError(http.StatusForbidden, ErrCodeForbidden, msg)
}

func ErrNotFound(msg string) *AppError {
	return NewAppError(http.StatusNotFound, ErrCodeNotFound, msg)
}

func ErrGone(msg string) *AppError {
	return NewAppError(http.StatusGone, ErrCodeGone, msg)
}

func ErrConflict(code, msg string, details ...map[string]any) *AppError {
	return NewAppError(http.StatusConflict, code, msg, details...)
}

func ErrPrecondition(msg string) *AppError {
	return NewAppError(http.StatusPreconditionFailed, ErrCodePreconditionFailed, msg)
}

func ErrUnprocessable(msg string) *AppError {
	return NewAppError(http.StatusUnprocessableEntity, ErrCodeInvalidArgument, msg)
}

func ErrPayloadTooLarge(msg string) *AppError {
	return NewAppError(http.StatusRequestEntityTooLarge, ErrCodeFileTooLarge, msg)
}

func ErrRateLimited(msg string, details ...map[string]any) *AppError {
	return NewAppError(http.StatusTooManyRequests, ErrCodeRateLimited, msg, details...)
}

func ErrInternal(msg string) *AppError {
	return NewAppError(http.StatusInternalServerError, ErrCodeInternal, msg)
}
