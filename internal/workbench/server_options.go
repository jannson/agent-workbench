package workbench

// ServerOptions configures integrations that are intentionally not part of
// the browser-facing Magi Dock settings.
type ServerOptions struct {
	// ControlToken authorizes the loopback-only Hub control API.
	ControlToken string
	// AllowSameOriginFrame lets a same-origin Hub embed the workbench UI.
	AllowSameOriginFrame bool
}
