export const TelemetryPathDiagram = () => (
  <div className="not-prose nuon-tele">
    <div className="nuon-tele-zone">
      <span className="nuon-tele-place">Customer environment</span>
      <div className="nuon-tele-body">
        <div className="nuon-tele-box">
          <span className="nuon-tele-name">Application</span>
          <span className="nuon-tele-detail">Sends logs, metrics, and traces</span>
        </div>
        <div className="nuon-tele-down">Private OTLP/HTTP</div>
        <div className="nuon-tele-box">
          <span className="nuon-tele-name">Runner Collector</span>
          <span className="nuon-tele-detail">Queues and forwards the data</span>
        </div>
      </div>
    </div>
    <div className="nuon-tele-hop">
      <span>HTTPS</span>
      <span>Nuon-issued credentials</span>
    </div>
    <div className="nuon-tele-zone">
      <span className="nuon-tele-place">Your Nuon BYOC deployment</span>
      <div className="nuon-tele-body">
        <div className="nuon-tele-box" data-tone="relay">
          <span className="nuon-tele-name">Telemetry relay</span>
          <span className="nuon-tele-detail">Verifies the install and attaches its org, app template, and install IDs</span>
        </div>
      </div>
    </div>
    <div className="nuon-tele-hop">
      <span>OTLP/HTTP(S)</span>
      <span>Your backend credentials, if required</span>
    </div>
    <div className="nuon-tele-zone">
      <span className="nuon-tele-place">Your observability backend</span>
      <div className="nuon-tele-body">
        <div className="nuon-tele-box">
          <span className="nuon-tele-name">Logs</span>
        </div>
        <div className="nuon-tele-box">
          <span className="nuon-tele-name">Metrics</span>
        </div>
        <div className="nuon-tele-box">
          <span className="nuon-tele-name">Traces</span>
        </div>
      </div>
    </div>
  </div>
);
