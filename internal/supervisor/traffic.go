package supervisor

import (
	"net/http"
	"proxyflow/internal/application"
	"proxyflow/internal/domain"
)

func registerTrafficAPI(mux *http.ServeMux, app application.Service, events *eventLog) {
	mux.HandleFunc("GET /api/traffic", func(w http.ResponseWriter, r *http.Request) {
		inventory, err := app.Store.Snapshot(r.Context())
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		permission := ""
		if err := app.TrafficPermission(); err != nil {
			permission = err.Error()
		}
		jsonReply(w, map[string]any{"config": inventory.Traffic, "permission_error": permission, "presets": domain.TrafficPresets()})
	})
	mux.HandleFunc("PUT /api/traffic", func(w http.ResponseWriter, r *http.Request) {
		var config domain.TrafficConfig
		if !decode(w, r, &config) {
			return
		}
		if err := app.SaveTraffic(r.Context(), config); err != nil {
			writeError(w, err.Error())
			return
		}
		events.add("traffic-settings-updated")
		w.WriteHeader(http.StatusNoContent)
	})
}
