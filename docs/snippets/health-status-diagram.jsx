export const HealthStatusDiagram = () => {
  const box = (name, detail, tone) => (
    <div key={name} className="nuon-tele-box" data-tone={tone}>
      <span className="nuon-tele-name">{name}</span>
      {detail && <span className="nuon-tele-detail">{detail}</span>}
    </div>
  );
  return (
    <div className="not-prose nuon-tele" data-compact="true">
      <div className="nuon-tele-zone">
        <span className="nuon-tele-place">What Nuon looks at</span>
        <div className="nuon-tele-body">
          {box("Kubernetes resources", "Checked automatically")}
          {box("Probes", "HTTP or TCP")}
          {box("Custom checks", "Reported by your systems")}
        </div>
      </div>
      <div className="nuon-tele-hop" />
      <div className="nuon-tele-zone">
        <span className="nuon-tele-place">One status per component</span>
        <div className="nuon-tele-body">
          {box("Component health", "Debounced, so a brief blip doesn't change it", "relay")}
        </div>
      </div>
      <div className="nuon-tele-hop" />
      <div className="nuon-tele-zone">
        <span className="nuon-tele-place">Where it's used</span>
        <div className="nuon-tele-body">
          {box("Health badge", "And the Resources tab")}
          {box("Slack and webhooks")}
          {box("Deploy gate", "Opt-in")}
          {box("Timeline and uptime")}
        </div>
      </div>
    </div>
  );
};
