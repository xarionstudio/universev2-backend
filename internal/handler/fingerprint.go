package handler

import (
	"strconv"

	"github.com/gofiber/fiber/v3"

	"universev/internal/model"
	"universev/internal/repository"
	"universev/internal/worker"
	"universev/pkg/response"
)

type FingerprintHandler struct {
	fpRepo *repository.FingerprintRepo
	worker *worker.FingerprintWorker
}

func NewFingerprintHandler(fpRepo *repository.FingerprintRepo, worker *worker.FingerprintWorker) *FingerprintHandler {
	return &FingerprintHandler{
		fpRepo: fpRepo,
		worker: worker,
	}
}

// GetDeviceStatus — GET /api/fingerprint/devices
func (h *FingerprintHandler) GetDeviceStatus(c fiber.Ctx) error {
	devices, err := h.fpRepo.GetAllDevices()
	if err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "Failed to fetch fingerprint devices: "+err.Error())
	}
	return response.Success(c, fiber.StatusOK, "Success fetch devices", devices)
}

// createDeviceRequest — pointer IsActive distinguishes "omitted" (default
// active) from an explicit false, which needs special handling on insert.
type createDeviceRequest struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	IPAddress string `json:"ipAddress"`
	Port      int    `json:"port"`
	ComKey    int    `json:"comKey"`
	Location  string `json:"location"`
	IsActive  *bool  `json:"isActive"`
}

// CreateDevice — POST /api/fingerprint/devices
func (h *FingerprintHandler) CreateDevice(c fiber.Ctx) error {
	var req createDeviceRequest
	if err := c.Bind().JSON(&req); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "Invalid request body")
	}

	if req.Code == "" || req.IPAddress == "" {
		return response.Error(c, fiber.StatusBadRequest, "Device code and IP address are required")
	}

	if req.Port <= 0 {
		req.Port = 80 // default HTTP port for the SOAP endpoint (/iWsService), matches schema/seed default
	}

	wantActive := req.IsActive == nil || *req.IsActive

	dev := model.FingerprintDevice{
		Code:      req.Code,
		Name:      req.Name,
		IPAddress: req.IPAddress,
		Port:      req.Port,
		ComKey:    req.ComKey,
		Location:  req.Location,
		IsActive:  wantActive,
	}
	if err := h.fpRepo.CreateDevice(&dev); err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "Failed to create fingerprint device: "+err.Error())
	}

	// GORM omits zero-value fields carrying a `default` tag from the INSERT,
	// so IsActive=false would silently become the column default (true).
	// Persist an inactive create with an explicit follow-up save instead.
	if !wantActive {
		dev.IsActive = false
		if err := h.fpRepo.UpdateDevice(&dev); err != nil {
			return response.Error(c, fiber.StatusInternalServerError, "Failed to create fingerprint device: "+err.Error())
		}
	}

	return response.Success(c, fiber.StatusCreated, "Fingerprint device created successfully", dev)
}

// updateDeviceRequest — partial update payload. Pointer fields distinguish
// "field omitted" (nil, keep existing value) from an explicit zero value,
// so a PUT without isActive no longer deactivates the device.
type updateDeviceRequest struct {
	Code      *string `json:"code"`
	Name      *string `json:"name"`
	IPAddress *string `json:"ipAddress"`
	Port      *int    `json:"port"`
	ComKey    *int    `json:"comKey"`
	Location  *string `json:"location"`
	IsActive  *bool   `json:"isActive"`
}

// UpdateDevice — PUT /api/fingerprint/devices/:id
func (h *FingerprintHandler) UpdateDevice(c fiber.Ctx) error {
	idParam := c.Params("id")
	id, err := strconv.ParseUint(idParam, 10, 32)
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, "Invalid device ID")
	}

	existing, err := h.fpRepo.GetDeviceByID(uint(id))
	if err != nil {
		return response.Error(c, fiber.StatusNotFound, "Fingerprint device not found")
	}

	var req updateDeviceRequest
	if err := c.Bind().JSON(&req); err != nil {
		return response.Error(c, fiber.StatusBadRequest, "Invalid request body")
	}

	// Required fields: apply only when sent with a non-empty/valid value
	if req.Code != nil && *req.Code != "" {
		existing.Code = *req.Code
	}
	if req.Name != nil && *req.Name != "" {
		existing.Name = *req.Name
	}
	if req.IPAddress != nil && *req.IPAddress != "" {
		existing.IPAddress = *req.IPAddress
	}
	if req.Port != nil && *req.Port > 0 {
		existing.Port = *req.Port
	}
	// Optional fields: apply whenever sent (explicit zero values are valid)
	if req.ComKey != nil && *req.ComKey >= 0 {
		existing.ComKey = *req.ComKey
	}
	if req.Location != nil {
		existing.Location = *req.Location
	}
	if req.IsActive != nil {
		existing.IsActive = *req.IsActive
	}

	if err := h.fpRepo.UpdateDevice(existing); err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "Failed to update device: "+err.Error())
	}

	return response.Success(c, fiber.StatusOK, "Device updated successfully", existing)
}

// DeleteDevice — DELETE /api/fingerprint/devices/:id
func (h *FingerprintHandler) DeleteDevice(c fiber.Ctx) error {
	idParam := c.Params("id")
	id, err := strconv.ParseUint(idParam, 10, 32)
	if err != nil {
		return response.Error(c, fiber.StatusBadRequest, "Invalid device ID")
	}

	if err := h.fpRepo.DeleteDevice(uint(id)); err != nil {
		return response.Error(c, fiber.StatusInternalServerError, "Failed to delete device: "+err.Error())
	}

	return response.Success(c, fiber.StatusOK, "Device deleted successfully", nil)
}

// SyncNow — POST /api/fingerprint/sync
func (h *FingerprintHandler) SyncNow(c fiber.Ctx) error {
	if h.worker == nil {
		return response.Error(c, fiber.StatusInternalServerError, "Fingerprint worker is not initialized")
	}

	// Tombol manual = replay penuh memori mesin (reset watermark), sehingga
	// scan lama milik karyawan yang baru didaftarkan ikut terisi.
	totalSynced := h.worker.SyncAllDevicesFull()
	return response.Success(c, fiber.StatusOK, "Fingerprint sync completed", fiber.Map{
		"totalSynced": totalSynced,
	})
}
