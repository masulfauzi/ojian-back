// Package response menyediakan format response JSON standar untuk semua endpoint.
package response

import (
	"github.com/gofiber/fiber/v2"

	"github.com/USERNAME/exam-api/internal/shared/apperror"
	"github.com/USERNAME/exam-api/internal/shared/pagination"
)

// SuccessBody adalah bentuk response sukses. `meta` hanya diisi pada endpoint list.
type SuccessBody struct {
	Success bool             `json:"success" example:"true"`
	Message string           `json:"message" example:"OK"`
	Data    any              `json:"data,omitempty"`
	Meta    *pagination.Meta `json:"meta,omitempty"`
}

// ErrorBody adalah bentuk response error. `errors` hanya diisi pada error validasi.
type ErrorBody struct {
	Success bool                  `json:"success" example:"false"`
	Message string                `json:"message" example:"Validasi gagal"`
	Errors  []apperror.FieldError `json:"errors,omitempty"`
}

func OK(c *fiber.Ctx, message string, data any) error {
	return Success(c, fiber.StatusOK, message, data)
}

func Created(c *fiber.Ctx, message string, data any) error {
	return Success(c, fiber.StatusCreated, message, data)
}

func Success(c *fiber.Ctx, status int, message string, data any) error {
	return c.Status(status).JSON(SuccessBody{Success: true, Message: message, Data: data})
}

func Paginated(c *fiber.Ctx, message string, data any, meta pagination.Meta) error {
	return c.Status(fiber.StatusOK).JSON(SuccessBody{Success: true, Message: message, Data: data, Meta: &meta})
}

func Error(c *fiber.Ctx, status int, message string, fields []apperror.FieldError) error {
	return c.Status(status).JSON(ErrorBody{Success: false, Message: message, Errors: fields})
}
