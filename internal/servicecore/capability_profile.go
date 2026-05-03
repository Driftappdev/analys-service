package servicecore

// CapabilityProfile documents enterprise package targets for this service.
type CapabilityProfile struct {
	ServiceName         string
	InboundHTTP         bool
	InboundGRPC         bool
	InboundEvent        bool
	OutboundGRPCClient  bool
	OutboundEvent       bool
	HasDBOrMigration    bool
	RecommendedPackages []string
}

func EnterpriseCapabilityProfile() CapabilityProfile {
	return CapabilityProfile{
		ServiceName:         "analys-service",
		InboundHTTP:         false,
		InboundGRPC:         false,
		InboundEvent:        true,
		OutboundGRPCClient:  false,
		OutboundEvent:       false,
		HasDBOrMigration:    false,
		RecommendedPackages: []string{"engine-core/messaging", "engine-core/messaging/idempotency", "engine-core/runtime/app", "middleware/metrics", "middleware/recovery", "middleware/requestid", "middleware/retry", "middleware/timeout", "middleware/validation"},
	}
}
