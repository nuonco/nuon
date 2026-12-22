export const SelfHostedDiagram = () => {
  const box = (name, detail, tone) => (
    <div className="nuon-arch-box" data-tone={tone}>
      <span className="nuon-arch-name">{name}</span>
      {detail && <span className="nuon-arch-detail">{detail}</span>}
    </div>
  );
  return (
    <div className="not-prose nuon-arch">
      <div className="nuon-arch-zone">
        <div className="nuon-arch-head">
          <span>Your cloud account</span>
          <span>AWS, Azure, or GCP</span>
        </div>
        <div className="nuon-arch-group">
          <span className="nuon-arch-label">Control plane on EKS, AKS, or GKE</span>
          <div className="nuon-arch-row">
            {box("dashboard-ui", "The Nuon dashboard")}
            <span className="nuon-arch-hop">API calls</span>
            {box("ctl-api", "Runs the control plane", "accent")}
            <span className="nuon-arch-hop">Triggers builds</span>
            {box("Build Runner", "Builds OCI artifacts")}
          </div>
        </div>
        <div className="nuon-arch-row nuon-arch-deps">
          <div className="nuon-arch-group">
            <span className="nuon-arch-label">Used by ctl-api</span>
            <div className="nuon-arch-stores">
              {box("Postgres")}
              {box("ClickHouse")}
              {box("Temporal")}
              {box("Blob storage")}
            </div>
          </div>
          <div className="nuon-arch-group">
            <span className="nuon-arch-label">Build Runner pushes here</span>
            {box("Container registry")}
          </div>
        </div>
      </div>
      <div className="nuon-arch-up">
        <span>Polls ctl-api for jobs</span>
        <span>Pulls artifacts from the registry</span>
      </div>
      <div className="nuon-arch-zone">
        <div className="nuon-arch-head">
          <span>Customer clouds</span>
          <span>AWS, Azure, or GCP</span>
        </div>
        <div className="nuon-arch-row" data-pair="true">
          {box("Nuon Runner", "Runs in the customer's cloud")}
          <span className="nuon-arch-hop">Deploys</span>
          {box("Installs", "Your app, running for that customer")}
        </div>
      </div>
    </div>
  );
};
