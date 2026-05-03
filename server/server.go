package server

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"analytics/analytics"
	"analytics/ingestion"
)

// ─────────────────────────────────────────────
//  Server
// ─────────────────────────────────────────────

type Server struct {
	pipeline *ingestion.Pipeline
	engine   *analytics.Engine
	builder  *analytics.ReportBuilder
	mux      *http.ServeMux
}

func New(pipeline *ingestion.Pipeline, engine *analytics.Engine) *Server {
	s := &Server{
		pipeline: pipeline,
		engine:   engine,
		builder:  analytics.NewReportBuilder(engine),
		mux:      http.NewServeMux(),
	}
	s.registerRoutes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) registerRoutes() {
	// Ingest endpoint — called by message bus adapter or webhook
	s.mux.HandleFunc("POST /events/ingest", s.handleIngest)

	// Dashboard report cards
	s.mux.HandleFunc("GET /reports", s.handleAllReports)
	s.mux.HandleFunc("GET /reports/{category}", s.handleReportsByCategory)

	// Specific analytics
	s.mux.HandleFunc("GET /analytics/trip/overview", s.handleTripOverview)
	s.mux.HandleFunc("GET /analytics/trip/heatmap", s.handleTripHeatmap)
	s.mux.HandleFunc("GET /analytics/trip/routes", s.handleTopRoutes)
	s.mux.HandleFunc("GET /analytics/finance/overview", s.handleFinanceOverview)
	s.mux.HandleFunc("GET /analytics/finance/payments", s.handlePaymentMethods)
	s.mux.HandleFunc("GET /analytics/coupon/usage", s.handleCouponUsage)
	s.mux.HandleFunc("GET /analytics/reward/points", s.handleRewardPoints)
	s.mux.HandleFunc("GET /analytics/driver/performance", s.handleDriverPerformance)
	s.mux.HandleFunc("GET /analytics/routing/efficiency", s.handleRoutingEfficiency)
	s.mux.HandleFunc("GET /analytics/user/behavior", s.handleUserBehavior)

	// Health & metrics
	s.mux.HandleFunc("GET /health", s.handleHealth)
	s.mux.HandleFunc("GET /metrics/ingestion", s.handleIngestionMetrics)
	s.mux.HandleFunc("POST /internal/admin/control", s.handleAdminControl)
}

// ─────────────────────────────────────────────
//  Handlers
// ─────────────────────────────────────────────

func (s *Server) handleIngest(w http.ResponseWriter, r *http.Request) {
	if err := s.pipeline.Ingest(r.Context(), readBody(r)); err != nil {
		jsonErr(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) handleAllReports(w http.ResponseWriter, r *http.Request) {
	jsonOK(w, s.builder.BuildAll())
}

func (s *Server) handleReportsByCategory(w http.ResponseWriter, r *http.Request) {
	cat := r.PathValue("category")
	jsonOK(w, s.builder.BuildByCategory(cat))
}

func (s *Server) handleTripOverview(w http.ResponseWriter, r *http.Request) {
	jsonOK(w, s.builder.BuildByCategory("trip"))
}

func (s *Server) handleTripHeatmap(w http.ResponseWriter, r *http.Request) {
	ts := s.engine.Trip.Overall()
	ts.RLock()
	defer ts.RUnlock()
	heatmap := make([]map[string]interface{}, 24)
	for i := 0; i < 24; i++ {
		heatmap[i] = map[string]interface{}{
			"hour":  i,
			"label": fmt.Sprintf("%02d:00", i),
			"count": ts.ByHour[i],
		}
	}
	jsonOK(w, heatmap)
}

func (s *Server) handleTopRoutes(w http.ResponseWriter, r *http.Request) {
	ts := s.engine.Trip.Overall()
	ts.RLock()
	top := analytics.TopN(ts.TopRoutePairs, 20)
	ts.RUnlock()
	jsonOK(w, top)
}

func (s *Server) handleFinanceOverview(w http.ResponseWriter, r *http.Request) {
	jsonOK(w, s.builder.BuildByCategory("finance"))
}

func (s *Server) handlePaymentMethods(w http.ResponseWriter, r *http.Request) {
	snap := s.engine.Finance.Snapshot()
	snap.RLock()
	defer snap.RUnlock()
	jsonOK(w, map[string]interface{}{
		"by_method":       snap.ByMethod,
		"failure_reasons": snap.FailureReasons,
		"total_refunds":   snap.TotalRefunds,
	})
}

func (s *Server) handleCouponUsage(w http.ResponseWriter, r *http.Request) {
	jsonOK(w, s.engine.Coupon.Stats())
}

func (s *Server) handleRewardPoints(w http.ResponseWriter, r *http.Request) {
	cs := s.engine.Coupon.Stats()
	cs.RLock()
	defer cs.RUnlock()
	jsonOK(w, map[string]interface{}{
		"earned":        cs.TotalPointsEarned,
		"redeemed":      cs.TotalPointsRedeemed,
		"balance":       cs.TotalPointsEarned - cs.TotalPointsRedeemed,
		"tier_upgrades": cs.TierUpgrades,
	})
}

func (s *Server) handleDriverPerformance(w http.ResponseWriter, r *http.Request) {
	jsonOK(w, map[string]interface{}{
		"top_drivers":       s.engine.Driver.TopDriversByTrips(20),
		"zone_distribution": s.engine.Driver.ZoneDistribution,
		"online_count":      s.engine.Driver.TotalOnlineDrivers,
		"avg_fleet_rating":  s.engine.Driver.AvgFleetRating,
	})
}

func (s *Server) handleRoutingEfficiency(w http.ResponseWriter, r *http.Request) {
	jsonOK(w, s.engine.Routing.Stats())
}

func (s *Server) handleUserBehavior(w http.ResponseWriter, r *http.Request) {
	jsonOK(w, s.engine.User.Stats())
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	jsonOK(w, map[string]interface{}{
		"status": "ok",
		"time":   time.Now(),
	})
}

func (s *Server) handleIngestionMetrics(w http.ResponseWriter, r *http.Request) {
	m := s.pipeline.Metrics()
	m.Lock()
	defer m.Unlock()
	jsonOK(w, map[string]interface{}{
		"total_received": m.TotalReceived,
		"total_parsed":   m.TotalParsed,
		"total_failed":   m.TotalFailed,
		"by_source":      m.BySource,
		"by_type":        m.ByType,
	})
}

func (s *Server) handleAdminControl(w http.ResponseWriter, r *http.Request) {
	secret := strings.TrimSpace(os.Getenv("ADMIN_CONTROL_SHARED_SECRET"))
	if secret != "" && r.Header.Get("X-Admin-Secret") != secret {
		jsonErr(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var req map[string]any
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		jsonErr(w, "invalid_json", http.StatusBadRequest)
		return
	}
	action, _ := req["action"].(string)
	if strings.TrimSpace(action) == "" {
		jsonErr(w, "action_required", http.StatusBadRequest)
		return
	}
	jsonOK(w, map[string]any{"accepted": true, "service": "analys-service", "action": action})
}

// ─────────────────────────────────────────────
//  Helpers
// ─────────────────────────────────────────────

func jsonOK(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("json encode", "err", err)
	}
}

func jsonErr(w http.ResponseWriter, msg string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func readBody(r *http.Request) []byte {
	buf, _ := io.ReadAll(r.Body)
	return buf
}
