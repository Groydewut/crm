package http

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"business-management/internal/catalog"
)

type productService interface {
	List(context.Context, catalog.ListFilter) (catalog.ListResult, error)
	Get(context.Context, string) (catalog.Product, error)
	Create(context.Context, catalog.CreateInput) (catalog.Product, error)
	Update(context.Context, string, catalog.UpdateInput) (catalog.Product, error)
	ListVariants(context.Context, string) ([]catalog.Variant, error)
	CreateVariant(context.Context, string, catalog.CreateVariantInput) (catalog.Variant, error)
	UpdateVariant(context.Context, string, string, catalog.UpdateVariantInput) (catalog.Variant, error)
	ArchiveVariant(context.Context, string, string) error
	ListOptions(context.Context, string) ([]catalog.ProductOption, error)
	GetOption(context.Context, string, string) (catalog.ProductOption, error)
	CreateOption(context.Context, string, catalog.CreateOptionInput) (catalog.ProductOption, error)
	UpdateOption(context.Context, string, string, catalog.UpdateOptionInput) (catalog.ProductOption, error)
	ArchiveOption(context.Context, string, string) error
	ListOptionValues(context.Context, string, string) ([]catalog.ProductOptionValue, error)
	CreateOptionValue(context.Context, string, string, catalog.CreateOptionValueInput) (catalog.ProductOptionValue, error)
	UpdateOptionValue(context.Context, string, string, string, catalog.UpdateOptionValueInput) (catalog.ProductOptionValue, error)
	ArchiveOptionValue(context.Context, string, string, string) error
	ListVariantOptions(context.Context, string, string) ([]catalog.VariantOption, error)
	SetVariantOption(context.Context, string, string, catalog.SetVariantOptionInput) error
	RemoveVariantOption(context.Context, string, string, string) error
	CheckPublication(context.Context, string) ([]catalog.PublicationIssue, error)
	Publish(context.Context, string) (catalog.Product, error)
	Unpublish(context.Context, string) (catalog.Product, error)
	ListHistory(context.Context, string, int) ([]catalog.ProductHistoryEntry, error)
	ArchiveProduct(context.Context, string) error
	SetCategories(context.Context, string, catalog.SetCategoriesInput) (catalog.Product, error)
	ListImages(context.Context, string) ([]catalog.ProductImage, error)
	CreateImage(context.Context, string, catalog.CreateImageInput) (catalog.ProductImage, error)
	UpdateImage(context.Context, string, string, catalog.UpdateImageInput) (catalog.ProductImage, error)
	DeleteImage(context.Context, string, string) error
}

func registerProductRoutes(mux *http.ServeMux, service productService, mediaDirs ...string) {
	mediaDir := "./uploads"
	if len(mediaDirs) > 0 && strings.TrimSpace(mediaDirs[0]) != "" {
		mediaDir = mediaDirs[0]
	}
	mux.HandleFunc("GET /api/v1/products", func(w http.ResponseWriter, r *http.Request) { listProducts(w, r, service) })
	mux.HandleFunc("POST /api/v1/products", func(w http.ResponseWriter, r *http.Request) { createProduct(w, r, service) })
	mux.HandleFunc("GET /api/v1/products/{id}", func(w http.ResponseWriter, r *http.Request) { getProduct(w, r, service) })
	mux.HandleFunc("PATCH /api/v1/products/{id}", func(w http.ResponseWriter, r *http.Request) { updateProduct(w, r, service) })
	mux.HandleFunc("DELETE /api/v1/products/{id}", func(w http.ResponseWriter, r *http.Request) { archiveProduct(w, r, service) })
	mux.HandleFunc("PUT /api/v1/products/{id}/categories", func(w http.ResponseWriter, r *http.Request) { setProductCategories(w, r, service) })
	mux.HandleFunc("GET /api/v1/products/{id}/images", func(w http.ResponseWriter, r *http.Request) { listProductImages(w, r, service) })
	mux.HandleFunc("POST /api/v1/products/{id}/images", func(w http.ResponseWriter, r *http.Request) { createProductImage(w, r, service, mediaDir) })
	mux.HandleFunc("PATCH /api/v1/products/{id}/images/{imageId}", func(w http.ResponseWriter, r *http.Request) { updateProductImage(w, r, service, mediaDir) })
	mux.HandleFunc("DELETE /api/v1/products/{id}/images/{imageId}", func(w http.ResponseWriter, r *http.Request) { deleteProductImage(w, r, service, mediaDir) })
	mux.HandleFunc("GET /api/v1/products/{id}/publication-check", func(w http.ResponseWriter, r *http.Request) { checkProductPublication(w, r, service) })
	mux.HandleFunc("POST /api/v1/products/{id}/publish", func(w http.ResponseWriter, r *http.Request) { publishProduct(w, r, service) })
	mux.HandleFunc("POST /api/v1/products/{id}/unpublish", func(w http.ResponseWriter, r *http.Request) { unpublishProduct(w, r, service) })
	mux.HandleFunc("GET /api/v1/products/{id}/history", func(w http.ResponseWriter, r *http.Request) { listProductHistory(w, r, service) })
	mux.HandleFunc("GET /api/v1/products/{id}/variants", func(w http.ResponseWriter, r *http.Request) { listProductVariants(w, r, service) })
	mux.HandleFunc("POST /api/v1/products/{id}/variants", func(w http.ResponseWriter, r *http.Request) { createProductVariant(w, r, service) })
	mux.HandleFunc("PATCH /api/v1/products/{id}/variants/{variantId}", func(w http.ResponseWriter, r *http.Request) { updateProductVariant(w, r, service) })
	mux.HandleFunc("DELETE /api/v1/products/{id}/variants/{variantId}", func(w http.ResponseWriter, r *http.Request) { archiveProductVariant(w, r, service) })
	mux.HandleFunc("GET /api/v1/products/{id}/variants/{variantId}/options", func(w http.ResponseWriter, r *http.Request) { listVariantOptions(w, r, service) })
	mux.HandleFunc("PUT /api/v1/products/{id}/variants/{variantId}/options", func(w http.ResponseWriter, r *http.Request) { setVariantOption(w, r, service) })
	mux.HandleFunc("DELETE /api/v1/products/{id}/variants/{variantId}/options/{optionId}", func(w http.ResponseWriter, r *http.Request) { removeVariantOption(w, r, service) })
	mux.HandleFunc("GET /api/v1/products/{id}/options", func(w http.ResponseWriter, r *http.Request) { listProductOptions(w, r, service) })
	mux.HandleFunc("POST /api/v1/products/{id}/options", func(w http.ResponseWriter, r *http.Request) { createProductOption(w, r, service) })
	mux.HandleFunc("GET /api/v1/products/{id}/options/{optionId}", func(w http.ResponseWriter, r *http.Request) { getProductOption(w, r, service) })
	mux.HandleFunc("PATCH /api/v1/products/{id}/options/{optionId}", func(w http.ResponseWriter, r *http.Request) { updateProductOption(w, r, service) })
	mux.HandleFunc("DELETE /api/v1/products/{id}/options/{optionId}", func(w http.ResponseWriter, r *http.Request) { archiveProductOption(w, r, service) })
	mux.HandleFunc("GET /api/v1/products/{id}/options/{optionId}/values", func(w http.ResponseWriter, r *http.Request) { listProductOptionValues(w, r, service) })
	mux.HandleFunc("POST /api/v1/products/{id}/options/{optionId}/values", func(w http.ResponseWriter, r *http.Request) { createProductOptionValue(w, r, service) })
	mux.HandleFunc("PATCH /api/v1/products/{id}/options/{optionId}/values/{valueId}", func(w http.ResponseWriter, r *http.Request) { updateProductOptionValue(w, r, service) })
	mux.HandleFunc("DELETE /api/v1/products/{id}/options/{optionId}/values/{valueId}", func(w http.ResponseWriter, r *http.Request) { archiveProductOptionValue(w, r, service) })
}

func listProducts(w http.ResponseWriter, r *http.Request, s productService) {
	q := r.URL.Query()
	page, err := queryInt(q.Get("page"), 1)
	if err != nil || page < 1 {
		writeError(w, http.StatusBadRequest, "invalid_query", "page must be a positive integer", requestIDFromContext(r.Context()))
		return
	}
	perPage, err := queryInt(q.Get("per_page"), 20)
	if err != nil || perPage < 1 || perPage > 100 {
		writeError(w, http.StatusBadRequest, "invalid_query", "per_page must be between 1 and 100", requestIDFromContext(r.Context()))
		return
	}
	if page > int(^uint(0)>>1)/perPage {
		writeError(w, http.StatusBadRequest, "invalid_query", "page is too large", requestIDFromContext(r.Context()))
		return
	}
	filter := catalog.ListFilter{Search: strings.TrimSpace(q.Get("search")), Status: q.Get("status"), ProductType: q.Get("product_type"), Sort: q.Get("sort"), Order: q.Get("order"), Limit: perPage, Offset: (page - 1) * perPage}
	result, err := s.List(r.Context(), filter)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": result})
}

func getProduct(w http.ResponseWriter, r *http.Request, s productService) {
	item, err := s.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}

func createProduct(w http.ResponseWriter, r *http.Request, s productService) {
	var input catalog.CreateInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.Create(r.Context(), input)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data": item})
}

func updateProduct(w http.ResponseWriter, r *http.Request, s productService) {
	var input catalog.UpdateInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.Update(r.Context(), r.PathValue("id"), input)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}

func archiveProduct(w http.ResponseWriter, r *http.Request, s productService) {
	if err := s.ArchiveProduct(r.Context(), r.PathValue("id")); err != nil {
		writeProductError(w, err, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func setProductCategories(w http.ResponseWriter, r *http.Request, s productService) {
	var input catalog.SetCategoriesInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.SetCategories(r.Context(), r.PathValue("id"), input)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item.Categories})
}
func listProductImages(w http.ResponseWriter, r *http.Request, s productService) {
	items, err := s.ListImages(r.Context(), r.PathValue("id"))
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}

const (
	maxProductImageSize      = 10 << 20
	maxProductImageDimension = 12000
	maxProductImagePixels    = 40_000_000
)

func createProductImage(w http.ResponseWriter, r *http.Request, s productService, mediaDir string) {
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
		uploadProductImage(w, r, s, mediaDir)
		return
	}
	var input catalog.CreateImageInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.CreateImage(r.Context(), r.PathValue("id"), input)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data": item})
}

func validProductImageDimensions(width, height int) bool {
	return width > 0 && height > 0 && width <= maxProductImageDimension && height <= maxProductImageDimension && uint64(width)*uint64(height) <= maxProductImagePixels
}

func validateUploadedImage(data []byte) (string, error) {
	if len(data) < 12 {
		return "", errors.New("file is not a valid JPEG, PNG or WebP image")
	}
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		if uint64(binary.LittleEndian.Uint32(data[4:8]))+8 != uint64(len(data)) {
			return "", errors.New("WebP file has an invalid RIFF length")
		}
		foundImageBitstream := false
		offset := 12
		for offset+8 <= len(data) {
			chunkType := string(data[offset : offset+4])
			chunkSize := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
			chunkStart := offset + 8
			chunkEnd := chunkStart + chunkSize
			if chunkEnd > len(data) {
				return "", errors.New("WebP file contains a truncated chunk")
			}
			chunk := data[chunkStart:chunkEnd]
			switch chunkType {
			case "VP8 ":
				if len(chunk) < 10 || !bytes.Equal(chunk[3:6], []byte{0x9d, 0x01, 0x2a}) {
					return "", errors.New("WebP lossy frame header is invalid")
				}
				width := binary.LittleEndian.Uint16(chunk[6:8]) & 0x3fff
				height := binary.LittleEndian.Uint16(chunk[8:10]) & 0x3fff
				if !validProductImageDimensions(int(width), int(height)) {
					return "", errors.New("WebP image dimensions exceed the allowed limits")
				}
				foundImageBitstream = true
			case "VP8L":
				if len(chunk) < 5 || chunk[0] != 0x2f {
					return "", errors.New("WebP lossless frame header is invalid")
				}
				width := 1 + (uint16(chunk[2]&0x3f) << 8) + uint16(chunk[1])
				height := 1 + (uint16(chunk[4]&0x0f) << 10) + (uint16(chunk[3]) << 2) + (uint16(chunk[2]&0xc0) >> 6)
				if !validProductImageDimensions(int(width), int(height)) {
					return "", errors.New("WebP image dimensions exceed the allowed limits")
				}
				foundImageBitstream = true
			}
			offset = chunkEnd + (chunkSize % 2)
		}
		if offset != len(data) {
			return "", errors.New("WebP file ends with an incomplete chunk header")
		}
		if !foundImageBitstream {
			return "", errors.New("WebP file does not contain a valid VP8 or VP8L image frame")
		}
		return ".webp", nil
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", errors.New("file is not a decodable JPEG or PNG image")
	}
	if !validProductImageDimensions(config.Width, config.Height) {
		return "", errors.New("image dimensions exceed the allowed limits")
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return "", errors.New("image data is corrupted or incomplete")
	}
	switch format {
	case "jpeg":
		return ".jpg", nil
	case "png":
		return ".png", nil
	default:
		return "", errors.New("only JPEG, PNG and WebP images are supported")
	}
}

func uploadProductImage(w http.ResponseWriter, r *http.Request, s productService, mediaDir string) {
	r.Body = http.MaxBytesReader(w, r.Body, maxProductImageSize+(1<<20))
	if err := r.ParseMultipartForm(maxProductImageSize); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_multipart", "invalid multipart form or request too large", requestIDFromContext(r.Context()))
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_file", "multipart field 'file' is required", requestIDFromContext(r.Context()))
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxProductImageSize+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_file", "could not read image", requestIDFromContext(r.Context()))
		return
	}
	if len(data) == 0 || len(data) > maxProductImageSize {
		writeError(w, http.StatusBadRequest, "invalid_file", "image must be between 1 byte and 10 MiB", requestIDFromContext(r.Context()))
		return
	}
	ext, validationErr := validateUploadedImage(data)
	if validationErr != nil {
		writeError(w, http.StatusBadRequest, "invalid_image", validationErr.Error(), requestIDFromContext(r.Context()))
		return
	}
	var randomID [16]byte
	if _, err := rand.Read(randomID[:]); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error", "could not create image identifier", requestIDFromContext(r.Context()))
		return
	}
	filename := hex.EncodeToString(randomID[:]) + ext
	productDir := filepath.Join(mediaDir, "products")
	if err := os.MkdirAll(productDir, 0750); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error", "could not prepare image storage", requestIDFromContext(r.Context()))
		return
	}
	path := filepath.Join(productDir, filename)
	if err := os.WriteFile(path, data, 0640); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error", "could not store image", requestIDFromContext(r.Context()))
		return
	}
	sortOrder := 0
	if raw := r.FormValue("sort_order"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			_ = os.Remove(path)
			writeError(w, http.StatusBadRequest, "validation_error", "sort_order must be a non-negative integer", requestIDFromContext(r.Context()))
			return
		}
		sortOrder = parsed
	}
	isPrimary := false
	if raw := r.FormValue("is_primary"); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			_ = os.Remove(path)
			writeError(w, http.StatusBadRequest, "validation_error", "is_primary must be true or false", requestIDFromContext(r.Context()))
			return
		}
		isPrimary = parsed
	}
	var altText *string
	if raw := strings.TrimSpace(r.FormValue("alt_text")); raw != "" {
		altText = &raw
	}
	input := catalog.CreateImageInput{ImageURL: "/media/products/" + filename, AltText: altText, SortOrder: sortOrder, IsPrimary: isPrimary}
	item, err := s.CreateImage(r.Context(), r.PathValue("id"), input)
	if err != nil {
		_ = os.Remove(path)
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data": item})
}

func updateProductImage(w http.ResponseWriter, r *http.Request, s productService, mediaDir string) {
	productID, imageID := r.PathValue("id"), r.PathValue("imageId")
	before, err := s.ListImages(r.Context(), productID)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	var input catalog.UpdateImageInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.UpdateImage(r.Context(), productID, imageID, input)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	for _, old := range before {
		if old.ID == imageID && old.ImageURL != item.ImageURL {
			removeLocalProductImage(mediaDir, old.ImageURL)
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}

func deleteProductImage(w http.ResponseWriter, r *http.Request, s productService, mediaDir string) {
	productID, imageID := r.PathValue("id"), r.PathValue("imageId")
	images, err := s.ListImages(r.Context(), productID)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	var imageURL string
	for _, item := range images {
		if item.ID == imageID {
			imageURL = item.ImageURL
			break
		}
	}
	if err := s.DeleteImage(r.Context(), productID, imageID); err != nil {
		writeProductError(w, err, r)
		return
	}
	if imageURL != "" {
		removeLocalProductImage(mediaDir, imageURL)
	}
	w.WriteHeader(http.StatusNoContent)
}

func removeLocalProductImage(mediaDir, imageURL string) {
	const prefix = "/media/products/"
	if !strings.HasPrefix(imageURL, prefix) {
		return
	}
	name := strings.TrimPrefix(imageURL, prefix)
	if name == "" || filepath.Base(name) != name {
		return
	}
	_ = os.Remove(filepath.Join(mediaDir, "products", name))
}

func checkProductPublication(w http.ResponseWriter, r *http.Request, s productService) {
	issues, err := s.CheckPublication(r.Context(), r.PathValue("id"))
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"ready": len(issues) == 0, "issues": issues}})
}

func publishProduct(w http.ResponseWriter, r *http.Request, s productService) {
	item, err := s.Publish(r.Context(), r.PathValue("id"))
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}

func unpublishProduct(w http.ResponseWriter, r *http.Request, s productService) {
	item, err := s.Unpublish(r.Context(), r.PathValue("id"))
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}

func listProductHistory(w http.ResponseWriter, r *http.Request, s productService) {
	limit, err := queryInt(r.URL.Query().Get("limit"), 50)
	if err != nil || limit < 1 || limit > 200 {
		writeError(w, http.StatusBadRequest, "invalid_query", "limit must be between 1 and 200", requestIDFromContext(r.Context()))
		return
	}
	items, err := s.ListHistory(r.Context(), r.PathValue("id"), limit)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}

func listProductVariants(w http.ResponseWriter, r *http.Request, s productService) {
	items, err := s.ListVariants(r.Context(), r.PathValue("id"))
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}

func createProductVariant(w http.ResponseWriter, r *http.Request, s productService) {
	var input catalog.CreateVariantInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.CreateVariant(r.Context(), r.PathValue("id"), input)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data": item})
}

func updateProductVariant(w http.ResponseWriter, r *http.Request, s productService) {
	var input catalog.UpdateVariantInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.UpdateVariant(r.Context(), r.PathValue("id"), r.PathValue("variantId"), input)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}

func archiveProductVariant(w http.ResponseWriter, r *http.Request, s productService) {
	if err := s.ArchiveVariant(r.Context(), r.PathValue("id"), r.PathValue("variantId")); err != nil {
		writeProductError(w, err, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeProductError(w http.ResponseWriter, err error, r *http.Request) {
	var blocked *catalog.PublicationBlockedError
	if errors.As(err, &blocked) {
		payload := map[string]any{"error": map[string]any{"code": "publication_blocked", "message": err.Error(), "issues": blocked.Issues}}
		if requestID := requestIDFromContext(r.Context()); requestID != "" {
			payload["request_id"] = requestID
		}
		writeJSON(w, http.StatusConflict, payload)
		return
	}
	switch {
	case errors.Is(err, catalog.ErrNotFound), errors.Is(err, catalog.ErrVariantNotFound), errors.Is(err, catalog.ErrCategoryNotFound), errors.Is(err, catalog.ErrOptionNotFound), errors.Is(err, catalog.ErrOptionValueNotFound), errors.Is(err, catalog.ErrImageNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error(), requestIDFromContext(r.Context()))
	case errors.Is(err, catalog.ErrInvalid):
		writeError(w, http.StatusBadRequest, "validation_error", err.Error(), requestIDFromContext(r.Context()))
	case errors.Is(err, catalog.ErrConflict), errors.Is(err, catalog.ErrCategoryNotLeaf):
		writeError(w, http.StatusConflict, "conflict", err.Error(), requestIDFromContext(r.Context()))
	default:
		writeError(w, http.StatusInternalServerError, "internal_server_error", "an unexpected error occurred", requestIDFromContext(r.Context()))
	}
}

func listProductOptions(w http.ResponseWriter, r *http.Request, s productService) {
	items, err := s.ListOptions(r.Context(), r.PathValue("id"))
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}
func getProductOption(w http.ResponseWriter, r *http.Request, s productService) {
	item, err := s.GetOption(r.Context(), r.PathValue("id"), r.PathValue("optionId"))
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}
func createProductOption(w http.ResponseWriter, r *http.Request, s productService) {
	var input catalog.CreateOptionInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.CreateOption(r.Context(), r.PathValue("id"), input)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data": item})
}
func updateProductOption(w http.ResponseWriter, r *http.Request, s productService) {
	var input catalog.UpdateOptionInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.UpdateOption(r.Context(), r.PathValue("id"), r.PathValue("optionId"), input)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}
func archiveProductOption(w http.ResponseWriter, r *http.Request, s productService) {
	if err := s.ArchiveOption(r.Context(), r.PathValue("id"), r.PathValue("optionId")); err != nil {
		writeProductError(w, err, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func listProductOptionValues(w http.ResponseWriter, r *http.Request, s productService) {
	items, err := s.ListOptionValues(r.Context(), r.PathValue("id"), r.PathValue("optionId"))
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}
func createProductOptionValue(w http.ResponseWriter, r *http.Request, s productService) {
	var input catalog.CreateOptionValueInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.CreateOptionValue(r.Context(), r.PathValue("id"), r.PathValue("optionId"), input)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data": item})
}
func updateProductOptionValue(w http.ResponseWriter, r *http.Request, s productService) {
	var input catalog.UpdateOptionValueInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	item, err := s.UpdateOptionValue(r.Context(), r.PathValue("id"), r.PathValue("optionId"), r.PathValue("valueId"), input)
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": item})
}
func archiveProductOptionValue(w http.ResponseWriter, r *http.Request, s productService) {
	if err := s.ArchiveOptionValue(r.Context(), r.PathValue("id"), r.PathValue("optionId"), r.PathValue("valueId")); err != nil {
		writeProductError(w, err, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func listVariantOptions(w http.ResponseWriter, r *http.Request, s productService) {
	items, err := s.ListVariantOptions(r.Context(), r.PathValue("id"), r.PathValue("variantId"))
	if err != nil {
		writeProductError(w, err, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": items})
}

func setVariantOption(w http.ResponseWriter, r *http.Request, s productService) {
	var input catalog.SetVariantOptionInput
	if err := decodeJSON(w, r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	if err := s.SetVariantOption(r.Context(), r.PathValue("id"), r.PathValue("variantId"), input); err != nil {
		writeProductError(w, err, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func removeVariantOption(w http.ResponseWriter, r *http.Request, s productService) {
	if err := s.RemoveVariantOption(r.Context(), r.PathValue("id"), r.PathValue("variantId"), r.PathValue("optionId")); err != nil {
		writeProductError(w, err, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
