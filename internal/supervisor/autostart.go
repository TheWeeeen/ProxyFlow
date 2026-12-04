package supervisor

import (
	"net/http"
	"proxyflow/internal/application"
	"proxyflow/internal/domain"
)

func registerAutostartAPI(mux *http.ServeMux, app application.Service, events *eventLog) {
	mux.HandleFunc("GET /api/autostart", func(w http.ResponseWriter, r *http.Request) {
		state := domain.AutostartState{Reason: "Автозапуск недоступен в этом режиме."}
		if app.Autostart != nil {
			var err error
			state, err = app.Autostart.State()
			if err != nil {
				jsonReply(w, domain.AutostartState{Reason: err.Error()})
				return
			}
		}
		jsonReply(w, state)
	})
	mux.HandleFunc("PUT /api/autostart", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Enabled *bool `json:"enabled"`
		}
		if !decode(w, r, &input) {
			return
		}
		if input.Enabled == nil {
			writeError(w, "укажите enabled")
			return
		}
		if app.Autostart == nil {
			writeError(w, "автозапуск недоступен в этом режиме")
			return
		}
		if err := app.Autostart.Set(*input.Enabled); err != nil {
			writeError(w, err.Error())
			return
		}
		events.add("autostart-updated")
		w.WriteHeader(http.StatusNoContent)
	})
}
