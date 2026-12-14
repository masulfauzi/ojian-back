// Package validator membungkus go-playground/validator dan menerjemahkan pesan error
// ke Bahasa Indonesia dalam bentuk apperror.
package validator

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/go-playground/validator/v10"
	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
)

const (
	// PasswordMinChars dan PasswordMaxBytes: bcrypt hanya memakai 72 byte pertama input.
	PasswordMinChars = 8
	PasswordMaxBytes = 72
)

type Validator struct {
	v *validator.Validate
}

func New() *Validator {
	v := validator.New(validator.WithRequiredStructEnabled())

	// Gunakan nama dari tag json agar field di pesan error sama dengan yang dikirim klien.
	v.RegisterTagNameFunc(func(f reflect.StructField) string {
		name := strings.SplitN(f.Tag.Get("json"), ",", 2)[0]
		if name == "-" {
			return ""
		}
		if name == "" {
			return f.Name
		}
		return name
	})

	// `password`: minimal 8 karakter dan maksimal 72 byte (batas bcrypt).
	_ = v.RegisterValidation("password", func(fl validator.FieldLevel) bool {
		s := fl.Field().String()
		return utf8.RuneCountInString(s) >= PasswordMinChars && len(s) <= PasswordMaxBytes
	})

	return &Validator{v: v}
}

// Struct memvalidasi struct dan mengembalikan *apperror.Error bertipe validasi bila gagal.
func (val *Validator) Struct(s any) error {
	err := val.v.Struct(s)
	if err == nil {
		return nil
	}
	var verrs validator.ValidationErrors
	if !errors.As(err, &verrs) {
		return apperror.Internal(err)
	}
	fields := make([]apperror.FieldError, 0, len(verrs))
	for _, fe := range verrs {
		fields = append(fields, apperror.FieldError{Field: fe.Field(), Message: message(fe)})
	}
	return apperror.Validation(fields)
}

// BindBody mem-parsing body JSON ke dst lalu memvalidasinya.
func (val *Validator) BindBody(c *fiber.Ctx, dst any) error {
	if err := c.BodyParser(dst); err != nil {
		return apperror.BadRequest("Body request tidak valid")
	}
	return val.Struct(dst)
}

func message(fe validator.FieldError) string {
	switch fe.Tag() {
	case "required":
		return "wajib diisi"
	case "email":
		return "format email tidak valid"
	case "min":
		if fe.Kind() == reflect.String {
			return fmt.Sprintf("minimal %s karakter", fe.Param())
		}
		return "minimal " + fe.Param()
	case "max":
		if fe.Kind() == reflect.String {
			return fmt.Sprintf("maksimal %s karakter", fe.Param())
		}
		return "maksimal " + fe.Param()
	case "len":
		if fe.Kind() == reflect.String {
			return fmt.Sprintf("harus %s karakter", fe.Param())
		}
		return "panjang harus " + fe.Param()
	case "numeric":
		return "harus berupa angka"
	case "datetime":
		return "format tanggal harus " + dateLayoutLabel(fe.Param())
	case "url":
		return "harus berupa URL yang valid"
	case "oneof":
		return "harus salah satu dari: " + strings.ReplaceAll(fe.Param(), " ", ", ")
	case "uuid", "uuid4":
		return "harus berupa UUID yang valid"
	case "password":
		return fmt.Sprintf("harus %d sampai %d karakter", PasswordMinChars, PasswordMaxBytes)
	default:
		return "tidak valid"
	}
}

func dateLayoutLabel(layout string) string {
	if layout == "2006-01-02" {
		return "YYYY-MM-DD"
	}
	return layout
}

// QueryUUID membaca query string berisi UUID (opsional). Nilai kosong menghasilkan nil.
func QueryUUID(c *fiber.Ctx, key string) (*uuid.UUID, error) {
	raw := c.Query(key)
	if raw == "" {
		return nil, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, apperror.Validation([]apperror.FieldError{{Field: key, Message: "harus berupa UUID yang valid"}})
	}
	return &id, nil
}

// ParamUUID membaca path parameter berisi UUID (wajib), atau 400 "ID tidak valid".
func ParamUUID(c *fiber.Ctx, key string) (uuid.UUID, error) {
	id, err := uuid.Parse(c.Params(key))
	if err != nil {
		return uuid.Nil, apperror.BadRequest("ID tidak valid")
	}
	return id, nil
}
