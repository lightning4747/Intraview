package http

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

type healthResponse struct {
	Body struct {
		Status string `json:"status"`
	}
}

func registerSystemRoutes(mux *http.ServeMux, api huma.API, deps Dependencies) {
	huma.Register(api, huma.Operation{
		OperationID: "get-healthz",
		Method:      http.MethodGet,
		Path:        "/healthz",
		Summary:     "Liveness probe",
		Tags:        []string{"System"},
	}, func(ctx context.Context, _ *struct{}) (*healthResponse, error) {
		resp := &healthResponse{}
		resp.Body.Status = "ok"
		return resp, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-readyz",
		Method:      http.MethodGet,
		Path:        "/readyz",
		Summary:     "Readiness probe",
		Tags:        []string{"System"},
	}, func(ctx context.Context, _ *struct{}) (*healthResponse, error) {
		if deps.IsDraining != nil && deps.IsDraining() {
			return nil, huma.NewError(http.StatusServiceUnavailable, "draining")
		}
		if deps.Readiness == nil {
			return nil, huma.NewError(http.StatusServiceUnavailable, "readiness checker not configured")
		}
		if err := deps.Readiness.CheckReady(ctx); err != nil {
			return nil, huma.NewError(http.StatusServiceUnavailable, "not ready")
		}
		resp := &healthResponse{}
		resp.Body.Status = "ready"
		return resp, nil
	})

	mux.HandleFunc("POST /webhooks/livekit", func(w http.ResponseWriter, r *http.Request) {
		if deps.LiveKitWebhooks == nil {
			writeJSONError(w, http.StatusUnauthorized, "webhook verifier not configured")
			return
		}
		evt, err := deps.LiveKitWebhooks.VerifyWebhook(r)
		if err != nil {
			writeJSONError(w, http.StatusUnauthorized, "invalid webhook signature")
			return
		}

		if (evt.Event == "participant_left" || evt.Event == "room_finished") && evt.RoomName != "" && deps.Interviews != nil {
			if err := deps.Interviews.HandleLiveKitWebhook(r.Context(), evt.RoomName, traceparentFromContext(r.Context())); err != nil {
				writeJSONError(w, http.StatusInternalServerError, "failed to process webhook")
				return
			}
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
	})
}
