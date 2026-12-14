package media

import (
	"io"

	"github.com/gofiber/fiber/v2"

	"github.com/masulfauzi/ojian-back/internal/shared/apperror"
	"github.com/masulfauzi/ojian-back/internal/shared/middleware"
	"github.com/masulfauzi/ojian-back/internal/shared/response"
	"github.com/masulfauzi/ojian-back/internal/shared/validator"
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
//	@Summary		Unggah media soal atau bukti izin
//	@Description	purpose kosong/question: media soal (png, jpg, gif, webp, mp3, ogg, wav, mp4, webm, pdf; SVG ditolak), izin question_bank.create. purpose=leave_proof: bukti izin siswa (JPEG, PNG, WebP diproses ulang tanpa metadata; PDF disimpan apa adanya; maks MAX_LEAVE_FILE_MB), izin my_leaves.create. Tipe divalidasi dari isi file. Kode error: FILE_TOO_LARGE (413), UNSUPPORTED_FILE_TYPE (415), INVALID_IMAGE (422), RATE_LIMITED (429).
//	@Tags			Media
//	@Accept			multipart/form-data
//	@Produce		json
//	@Security		BearerAuth
//	@Param			file	formData	file	true	"File media"
//	@Param			purpose	formData	string	false	"question (bawaan) | leave_proof"
//	@Success		201		{object}	response.SuccessBody{data=MediaResponse}
//	@Failure		400		{object}	response.ErrorBody
//	@Failure		401		{object}	response.ErrorBody
//	@Failure		403		{object}	response.ErrorBody
//	@Failure		413		{object}	response.ErrorBody
//	@Failure		415		{object}	response.ErrorBody
//	@Failure		422		{object}	response.ErrorBody
//	@Failure		429		{object}	response.ErrorBody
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
	limit := h.service.maxBytes
	leaveProof := c.FormValue("purpose") == PurposeLeaveProof
	if leaveProof {
		limit = h.service.att.MaxProofBytes
		// Tolak sebelum membaca isi berkas.
		if fh.Size > limit {
			return tooLarge(limit)
		}
	}
	f, err := fh.Open()
	if err != nil {
		return apperror.BadRequest("File tidak dapat dibaca")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return apperror.BadRequest("File tidak dapat dibaca")
	}
	if leaveProof {
		res, err := h.service.UploadLeaveProof(c.UserContext(), actor, fh.Filename, fh.Size, data)
		if err != nil {
			return err
		}
		return response.Created(c, "Bukti izin berhasil diunggah", res)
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
