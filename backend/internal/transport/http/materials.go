package http

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"business-management/internal/materials"
)

type materialsService interface {
	ListMaterials(context.Context, materials.ListFilter) (materials.ListResult[materials.Material], error)
	GetMaterial(context.Context, string) (materials.Material, error)
	CreateMaterial(context.Context, materials.CreateMaterialInput) (materials.Material, error)
	UpdateMaterial(context.Context, string, materials.UpdateMaterialInput) (materials.Material, error)
	ListPriceTiers(context.Context, string) ([]materials.PriceTier, error)
	CreatePriceTier(context.Context, string, materials.PriceTierInput) (materials.PriceTier, error)
	UpdatePriceTier(context.Context, string, string, materials.UpdatePriceTierInput) (materials.PriceTier, error)
	DeletePriceTier(context.Context, string, string) error
	SetCurrentPriceTier(context.Context, string, *string) (materials.Material, error)
	MaterialPriceHistory(context.Context, string, int) ([]materials.MaterialPriceHistory, error)
	ListCoatings(context.Context, materials.ListFilter) (materials.ListResult[materials.Coating], error)
	GetCoating(context.Context, string) (materials.Coating, error)
	CreateCoating(context.Context, materials.CreateCoatingInput) (materials.Coating, error)
	UpdateCoating(context.Context, string, materials.UpdateCoatingInput) (materials.Coating, error)
	CreateColor(context.Context, string, materials.CreateColorInput) (materials.CoatingColor, error)
	UpdateColor(context.Context, string, string, materials.UpdateColorInput) (materials.CoatingColor, error)
	CoatingPriceHistory(context.Context, string, int) ([]materials.CoatingPriceHistory, error)
	GetVariantRecipe(context.Context, string) (materials.VariantRecipe, error)
	ReplaceVariantRecipe(context.Context, string, materials.ReplaceVariantRecipeInput) (materials.VariantRecipe, error)
}

func registerMaterialsRoutes(mux *http.ServeMux, s materialsService) {
	mux.HandleFunc("GET /api/v1/materials", func(w http.ResponseWriter, r *http.Request) { listMaterials(w, r, s) })
	mux.HandleFunc("POST /api/v1/materials", func(w http.ResponseWriter, r *http.Request) { createMaterial(w, r, s) })
	mux.HandleFunc("GET /api/v1/materials/{id}", func(w http.ResponseWriter, r *http.Request) { getMaterial(w, r, s) })
	mux.HandleFunc("PATCH /api/v1/materials/{id}", func(w http.ResponseWriter, r *http.Request) { updateMaterial(w, r, s) })
	mux.HandleFunc("GET /api/v1/materials/{id}/price-tiers", func(w http.ResponseWriter, r *http.Request) { listPriceTiers(w, r, s) })
	mux.HandleFunc("POST /api/v1/materials/{id}/price-tiers", func(w http.ResponseWriter, r *http.Request) { createPriceTier(w, r, s) })
	mux.HandleFunc("PATCH /api/v1/materials/{id}/price-tiers/{tier_id}", func(w http.ResponseWriter, r *http.Request) { updatePriceTier(w, r, s) })
	mux.HandleFunc("DELETE /api/v1/materials/{id}/price-tiers/{tier_id}", func(w http.ResponseWriter, r *http.Request) { deletePriceTier(w, r, s) })
	mux.HandleFunc("PUT /api/v1/materials/{id}/current-price-tier", func(w http.ResponseWriter, r *http.Request) { setCurrentPriceTier(w, r, s) })
	mux.HandleFunc("GET /api/v1/materials/{id}/price-history", func(w http.ResponseWriter, r *http.Request) { materialPriceHistory(w, r, s) })
	mux.HandleFunc("GET /api/v1/coatings", func(w http.ResponseWriter, r *http.Request) { listCoatings(w, r, s) })
	mux.HandleFunc("POST /api/v1/coatings", func(w http.ResponseWriter, r *http.Request) { createCoating(w, r, s) })
	mux.HandleFunc("GET /api/v1/coatings/{id}", func(w http.ResponseWriter, r *http.Request) { getCoating(w, r, s) })
	mux.HandleFunc("PATCH /api/v1/coatings/{id}", func(w http.ResponseWriter, r *http.Request) { updateCoating(w, r, s) })
	mux.HandleFunc("POST /api/v1/coatings/{id}/colors", func(w http.ResponseWriter, r *http.Request) { createColor(w, r, s) })
	mux.HandleFunc("PATCH /api/v1/coatings/{id}/colors/{color_id}", func(w http.ResponseWriter, r *http.Request) { updateColor(w, r, s) })
	mux.HandleFunc("GET /api/v1/coatings/{id}/price-history", func(w http.ResponseWriter, r *http.Request) { coatingPriceHistory(w, r, s) })
	mux.HandleFunc("GET /api/v1/variants/{variant_id}/recipe", func(w http.ResponseWriter, r *http.Request) { getVariantRecipe(w, r, s) })
	mux.HandleFunc("PUT /api/v1/variants/{variant_id}/recipe", func(w http.ResponseWriter, r *http.Request) { replaceVariantRecipe(w, r, s) })
}

func materialsFilter(w http.ResponseWriter, r *http.Request) (materials.ListFilter, bool) {
	q := r.URL.Query()
	page, err := queryInt(q.Get("page"), 1)
	if err != nil || page < 1 {
		writeError(w, 400, "invalid_query", "page must be a positive integer", requestIDFromContext(r.Context()))
		return materials.ListFilter{}, false
	}
	perPage, err := queryInt(q.Get("per_page"), 20)
	if err != nil || perPage < 1 || perPage > 100 {
		writeError(w, 400, "invalid_query", "per_page must be between 1 and 100", requestIDFromContext(r.Context()))
		return materials.ListFilter{}, false
	}
	if page > int(^uint(0)>>1)/perPage {
		writeError(w, 400, "invalid_query", "page is too large", requestIDFromContext(r.Context()))
		return materials.ListFilter{}, false
	}
	f := materials.ListFilter{Search: strings.TrimSpace(q.Get("search")), Limit: perPage, Offset: (page - 1) * perPage}
	if raw := q.Get("is_active"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			writeError(w, 400, "invalid_query", "is_active must be true or false", requestIDFromContext(r.Context()))
			return f, false
		}
		f.Active = &v
	}
	return f, true
}
func listMaterials(w http.ResponseWriter, r *http.Request, s materialsService) {
	f, ok := materialsFilter(w, r)
	if !ok {
		return
	}
	v, err := s.ListMaterials(r.Context(), f)
	if err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	writeJSON(w, 200, map[string]any{"data": v})
}
func getMaterial(w http.ResponseWriter, r *http.Request, s materialsService) {
	v, err := s.GetMaterial(r.Context(), r.PathValue("id"))
	if err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	tiers, err := s.ListPriceTiers(r.Context(), v.ID)
	if err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	writeJSON(w, 200, map[string]any{"data": map[string]any{"material": v, "price_tiers": tiers}})
}
func createMaterial(w http.ResponseWriter, r *http.Request, s materialsService) {
	var in materials.CreateMaterialInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, 400, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	v, err := s.CreateMaterial(r.Context(), in)
	if err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	writeJSON(w, 201, map[string]any{"data": v})
}
func updateMaterial(w http.ResponseWriter, r *http.Request, s materialsService) {
	var in materials.UpdateMaterialInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, 400, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	v, err := s.UpdateMaterial(r.Context(), r.PathValue("id"), in)
	if err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	writeJSON(w, 200, map[string]any{"data": v})
}
func listPriceTiers(w http.ResponseWriter, r *http.Request, s materialsService) {
	v, err := s.ListPriceTiers(r.Context(), r.PathValue("id"))
	if err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	writeJSON(w, 200, map[string]any{"data": v})
}
func createPriceTier(w http.ResponseWriter, r *http.Request, s materialsService) {
	var in materials.PriceTierInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, 400, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	v, err := s.CreatePriceTier(r.Context(), r.PathValue("id"), in)
	if err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	writeJSON(w, 201, map[string]any{"data": v})
}
func updatePriceTier(w http.ResponseWriter, r *http.Request, s materialsService) {
	var in materials.UpdatePriceTierInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, 400, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	v, err := s.UpdatePriceTier(r.Context(), r.PathValue("id"), r.PathValue("tier_id"), in)
	if err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	writeJSON(w, 200, map[string]any{"data": v})
}
func deletePriceTier(w http.ResponseWriter, r *http.Request, s materialsService) {
	if err := s.DeletePriceTier(r.Context(), r.PathValue("id"), r.PathValue("tier_id")); err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func setCurrentPriceTier(w http.ResponseWriter, r *http.Request, s materialsService) {
	var in struct {
		PriceTierID materials.NullableString `json:"price_tier_id"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, 400, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	if !in.PriceTierID.Set {
		writeError(w, 400, "validation_error", "price_tier_id must be provided (UUID or null)", requestIDFromContext(r.Context()))
		return
	}
	v, err := s.SetCurrentPriceTier(r.Context(), r.PathValue("id"), in.PriceTierID.Value)
	if err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	writeJSON(w, 200, map[string]any{"data": v})
}
func materialPriceHistory(w http.ResponseWriter, r *http.Request, s materialsService) {
	limit, err := queryInt(r.URL.Query().Get("limit"), 50)
	if err != nil {
		writeError(w, 400, "invalid_query", "limit must be an integer", requestIDFromContext(r.Context()))
		return
	}
	v, err := s.MaterialPriceHistory(r.Context(), r.PathValue("id"), limit)
	if err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	writeJSON(w, 200, map[string]any{"data": v})
}
func listCoatings(w http.ResponseWriter, r *http.Request, s materialsService) {
	f, ok := materialsFilter(w, r)
	if !ok {
		return
	}
	v, err := s.ListCoatings(r.Context(), f)
	if err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	writeJSON(w, 200, map[string]any{"data": v})
}
func getCoating(w http.ResponseWriter, r *http.Request, s materialsService) {
	v, err := s.GetCoating(r.Context(), r.PathValue("id"))
	if err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	writeJSON(w, 200, map[string]any{"data": v})
}
func createCoating(w http.ResponseWriter, r *http.Request, s materialsService) {
	var in materials.CreateCoatingInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, 400, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	v, err := s.CreateCoating(r.Context(), in)
	if err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	writeJSON(w, 201, map[string]any{"data": v})
}
func updateCoating(w http.ResponseWriter, r *http.Request, s materialsService) {
	var in materials.UpdateCoatingInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, 400, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	v, err := s.UpdateCoating(r.Context(), r.PathValue("id"), in)
	if err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	writeJSON(w, 200, map[string]any{"data": v})
}
func createColor(w http.ResponseWriter, r *http.Request, s materialsService) {
	var in materials.CreateColorInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, 400, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	v, err := s.CreateColor(r.Context(), r.PathValue("id"), in)
	if err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	writeJSON(w, 201, map[string]any{"data": v})
}
func updateColor(w http.ResponseWriter, r *http.Request, s materialsService) {
	var in materials.UpdateColorInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, 400, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	v, err := s.UpdateColor(r.Context(), r.PathValue("id"), r.PathValue("color_id"), in)
	if err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	writeJSON(w, 200, map[string]any{"data": v})
}
func coatingPriceHistory(w http.ResponseWriter, r *http.Request, s materialsService) {
	limit, err := queryInt(r.URL.Query().Get("limit"), 50)
	if err != nil {
		writeError(w, 400, "invalid_query", "limit must be an integer", requestIDFromContext(r.Context()))
		return
	}
	v, err := s.CoatingPriceHistory(r.Context(), r.PathValue("id"), limit)
	if err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	writeJSON(w, 200, map[string]any{"data": v})
}
func getVariantRecipe(w http.ResponseWriter, r *http.Request, s materialsService) {
	v, err := s.GetVariantRecipe(r.Context(), r.PathValue("variant_id"))
	if err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	writeJSON(w, 200, map[string]any{"data": v})
}
func replaceVariantRecipe(w http.ResponseWriter, r *http.Request, s materialsService) {
	var in materials.ReplaceVariantRecipeInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, 400, "invalid_request", err.Error(), requestIDFromContext(r.Context()))
		return
	}
	v, err := s.ReplaceVariantRecipe(r.Context(), r.PathValue("variant_id"), in)
	if err != nil {
		writeMaterialsError(w, err, r)
		return
	}
	writeJSON(w, 200, map[string]any{"data": v})
}
func writeMaterialsError(w http.ResponseWriter, err error, r *http.Request) {
	switch {
	case errors.Is(err, materials.ErrNotFound):
		writeError(w, 404, "not_found", "requested material, coating, color, price tier, or variant was not found", requestIDFromContext(r.Context()))
	case errors.Is(err, materials.ErrInvalid):
		writeError(w, 400, "validation_error", err.Error(), requestIDFromContext(r.Context()))
	case errors.Is(err, materials.ErrConflict):
		writeError(w, 409, "conflict", err.Error(), requestIDFromContext(r.Context()))
	default:
		writeError(w, 500, "internal_server_error", "an unexpected error occurred", requestIDFromContext(r.Context()))
	}
}
