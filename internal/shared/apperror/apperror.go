// Package apperror mendefinisikan tipe error aplikasi yang dipetakan ke HTTP status
// oleh error handler global. Semua modul mengembalikan error lewat paket ini.
package apperror

import (
	"errors"
	"net/http"
)

type Code string

const (
	CodeBadRequest      Code = "BAD_REQUEST"
	CodeValidation      Code = "VALIDATION_ERROR"
	CodeUnauthorized    Code = "UNAUTHORIZED"
	CodeForbidden       Code = "FORBIDDEN"
	CodeNotFound        Code = "NOT_FOUND"
	CodeConflict        Code = "CONFLICT"
	CodeTooManyRequests Code = "TOO_MANY_REQUESTS"
	// CodeRoleNotActive: role aktif di token sudah dicabut/nonaktif. Frontend harus memanggil refresh.
	CodeRoleNotActive Code = "ROLE_NOT_ACTIVE"
	// CodeProductInactive: produk berbayar sekolah belum aktif atau masa langganannya habis; modul
	// produk hanya bisa dibaca (403).
	CodeProductInactive Code = "PRODUCT_INACTIVE"
	// CodeImpersonationForbidden: aksi tidak boleh dilakukan selama impersonasi (403).
	CodeImpersonationForbidden Code = "IMPERSONATION_FORBIDDEN"
	// CodeExamEventNotActive: event ujian belum aktif (belum dibayar) atau sudah ditutup/dibatalkan (409).
	CodeExamEventNotActive Code = "EXAM_EVENT_NOT_ACTIVE"
	CodeInternal           Code = "INTERNAL_ERROR"
)

// InternalMessage adalah pesan generik untuk error 500; detail asli hanya dicatat di log.
const InternalMessage = "Terjadi kesalahan pada server"

// FieldError menjelaskan satu kesalahan validasi pada field tertentu.
type FieldError struct {
	Field   string `json:"field" example:"email"`
	Message string `json:"message" example:"format email tidak valid"`
}

type Error struct {
	Code    Code
	Message string
	Fields  []FieldError
	// Status (opsional) menimpa pemetaan HTTP status bawaan; dipakai kode domain (lihat Coded).
	Status int
	// Err adalah penyebab asli (opsional), tidak pernah dikirim ke klien.
	Err error
}

func (e *Error) Error() string {
	if e.Err != nil {
		return e.Message + ": " + e.Err.Error()
	}
	return e.Message
}

func (e *Error) Unwrap() error { return e.Err }

// HTTPStatus memetakan kode error aplikasi ke HTTP status.
func (e *Error) HTTPStatus() int {
	if e.Status != 0 {
		return e.Status
	}
	switch e.Code {
	case CodeBadRequest, CodeValidation:
		return http.StatusBadRequest
	case CodeUnauthorized, CodeRoleNotActive:
		return http.StatusUnauthorized
	case CodeForbidden:
		return http.StatusForbidden
	case CodeNotFound:
		return http.StatusNotFound
	case CodeConflict:
		return http.StatusConflict
	case CodeTooManyRequests:
		return http.StatusTooManyRequests
	default:
		return http.StatusInternalServerError
	}
}

func New(code Code, message string) *Error { return &Error{Code: code, Message: message} }

func BadRequest(message string) *Error      { return New(CodeBadRequest, message) }
func Unauthorized(message string) *Error    { return New(CodeUnauthorized, message) }
func Forbidden(message string) *Error       { return New(CodeForbidden, message) }
func NotFound(message string) *Error        { return New(CodeNotFound, message) }
func Conflict(message string) *Error        { return New(CodeConflict, message) }
func TooManyRequests(message string) *Error { return New(CodeTooManyRequests, message) }
func RoleNotActive(message string) *Error   { return New(CodeRoleNotActive, message) }

// ImpersonationForbidden menolak aksi yang tidak boleh dilakukan saat menyamar sebagai admin sekolah.
func ImpersonationForbidden(message string) *Error {
	return Coded(CodeImpersonationForbidden, http.StatusForbidden, message)
}

func Validation(fields []FieldError) *Error {
	return &Error{Code: CodeValidation, Message: "Validasi gagal", Fields: fields}
}

// Coded membuat error domain dengan kode stabil yang dikirim ke klien (mis. NOT_SCHOOL_DAY)
// dan HTTP status tertentu (mis. 422, 413, 415).
func Coded(code Code, status int, message string) *Error {
	return &Error{Code: code, Message: message, Status: status}
}

// Internal membungkus error tak terduga. Pesan ke klien selalu generik.
func Internal(err error) *Error {
	return &Error{Code: CodeInternal, Message: InternalMessage, Err: err}
}

// PublicCode mengembalikan kode yang perlu dikirim ke klien agar bisa ditangani khusus
// (mis. ROLE_NOT_ACTIVE dan kode domain dari Coded). Kode lain cukup diwakili HTTP status
// sehingga dikosongkan.
func (e *Error) PublicCode() string {
	if e.Code == CodeRoleNotActive || e.Status != 0 {
		return string(e.Code)
	}
	return ""
}

// As mengambil *Error dari rantai error, bila ada.
func As(err error) (*Error, bool) {
	var appErr *Error
	if errors.As(err, &appErr) {
		return appErr, true
	}
	return nil, false
}

// HasCode memeriksa apakah err adalah *Error dengan kode tertentu.
func HasCode(err error, code Code) bool {
	appErr, ok := As(err)
	return ok && appErr.Code == code
}
