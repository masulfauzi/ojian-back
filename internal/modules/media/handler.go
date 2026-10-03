package media

import (
	"io"

	"github.com/gofiber/fiber/v2"

	"github.com/USERNAME/exam-api/internal/shared/apperror"
	"github.com/USERNAME/exam-api/internal/shared/middleware"
	"github.com/USERNAME/exam-api/internal/shared/response"
	"github.com/USERNAME/exam-api/internal/shared/validator"
)

// Handler adalah lapisan HTTP modul media.
type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

// Upload godoc
//
//	@Summary		Unggah media soal
//	@Description	Unggah gambar/audio/video/PDF untuk soal (png, jpg, gif, webp, mp3, ogg, wav, mp4, webm, pdf; SVG ditolak). Tipe divalidasi dari isi file. Soal mereferensikan media lewat media_id. Hanya pengguna sekolah. Izin: question_bank.create.
//	@Tags			Media
//	@Accept			multipart/form-data
//	@Produce		json
//	@Security		BearerAuth
//	@Param			file	formData	file	true	"File media"
//	@Success		201		{object}	response.SuccessBody{data=MediaResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Router			/media [post]
func (h *Handler) Upload(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	school, err := validator.QueryUUID(c, "school_id")
	if err != nil {
		return err
	}
	fh, err := c.FormFile("file")
	if err != nil {
		return apperror.BadRequest("File wajib diunggah pada field 'file'")
	}
	f, err := fh.Open()
	if err != nil {
		return apperror.BadRequest("File tidak dapat dibaca")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, h.service.maxBytes+1))
	if err != nil {
		return apperror.BadRequest("File tidak dapat dibaca")
	}
	res, err := h.service.Upload(c.UserContext(), actor, UploadInput{SchoolID: school, Filename: fh.Filename, Size: fh.Size, Data: data})
	if err != nil {
		return err
	}
	return response.Created(c, "Media berhasil diunggah", res)
}

// Get godoc
//
//	@Summary		Detail media
//	@Description	Metadata media beserta URL bertanda tangan berumur pendek. Izin: question_bank.view.
//	@Tags			Media
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Media ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody{data=MediaResponse}
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Router			/media/{id} [get]
func (h *Handler) Get(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	school, err := validator.QueryUUID(c, "school_id")
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	res, err := h.service.Get(c.UserContext(), actor, school, id)
	if err != nil {
		return err
	}
	return response.OK(c, "OK", res)
}

// Delete godoc
//
//	@Summary		Hapus media
//	@Description	Soft delete. Media yang masih dipakai versi soal tidak dapat dihapus (409). Izin: question_bank.delete.
//	@Tags			Media
//	@Produce		json
//	@Security		BearerAuth
//	@Param			id			path		string	true	"Media ID (UUID)"
//	@Param			school_id	query		string	false	"Sekolah (wajib untuk pengguna platform)"
//	@Success		200			{object}	response.SuccessBody
//	@Failure		400			{object}	response.ErrorBody
//	@Failure		401			{object}	response.ErrorBody
//	@Failure		403			{object}	response.ErrorBody
//	@Failure		404			{object}	response.ErrorBody
//	@Failure		409			{object}	response.ErrorBody
//	@Router			/media/{id} [delete]
func (h *Handler) Delete(c *fiber.Ctx) error {
	actor, err := middleware.MustCurrentUser(c)
	if err != nil {
		return err
	}
	school, err := validator.QueryUUID(c, "school_id")
	if err != nil {
		return err
	}
	id, err := validator.ParamUUID(c, "id")
	if err != nil {
		return err
	}
	if err := h.service.Delete(c.UserContext(), actor, school, id); err != nil {
		return err
	}
	return response.OK(c, "Media berhasil dihapus", nil)
}
