export const AppTemplateDiagram = () => (
  <div
    className="not-prose nuon-infra nuon-pd"
    role="img"
    aria-label="An app template named acme lives in your git repo. It lists components and declares inputs and secrets. Each install sets its own values."
  >
    <div className="nuon-infra-concept nuon-pd-template">
      <div className="nuon-ab-head">
        <a className="nuon-ab-kicker" href="/concepts/apps">App template</a>
        <span className="nuon-pd-where">your git repo</span>
      </div>
      <div className="nuon-pd-template-name">acme</div>
      <div className="nuon-infra-components">
        <a className="nuon-infra-comps-title" href="/concepts/components">Components</a>
        <div className="nuon-infra-chips">
          <span className="nuon-infra-chip">API</span>
          <span className="nuon-infra-chip">Database</span>
          <span className="nuon-infra-chip">Storage bucket</span>
        </div>
      </div>
      <div className="nuon-infra-components">
        <span className="nuon-infra-comps-title">Set on each install</span>
        <div className="nuon-infra-chips">
          <a className="nuon-infra-chip" href="/concepts/app-inputs">Inputs</a>
          <a className="nuon-infra-chip" href="/concepts/app-secrets">Secrets</a>
        </div>
      </div>
    </div>
  </div>
);

export const InstallDiagram = () => {
  const Mark = () => (
    <path d="M24.272 0L15.525 5.05134V13.2295L8.44422 9.13842H8.44018L-0.000244141 14.0122V40.8304L8.43614 45.7042H8.44018L17.4979 40.4713V32.6521L24.272 36.5618L33.0191 31.5105V5.05134L24.272 0ZM1.97672 15.154L8.43614 11.4261H8.44018L15.5209 15.5131V29.2269L1.97672 21.4077V15.154ZM15.5209 39.3295L8.43614 43.4166L1.97672 39.6886V23.6913L15.5209 31.5105V39.3295ZM31.0422 30.3645L24.272 34.2742L17.5019 30.3687V16.6549L31.0461 24.474V30.3645H31.0422ZM31.0422 22.1904L17.4979 14.3713V6.19314L24.272 2.28359L31.0422 6.19314V22.1904Z" />
  );
  return (
    <div
      className="not-prose nuon-infra nuon-pd"
      role="img"
      aria-label="An install named globex runs in a customer's cloud account. The customer applies the stack, which holds the runner. The sandbox holds your components."
    >
      <div className="nuon-pd-zone nuon-pd-theirs">
        <div className="nuon-pd-zlabel">
          A customer's cloud account <span>AWS, Azure, or GCP</span>
        </div>
        <div className="nuon-infra-concept">
          <div className="nuon-ab-head">
            <a className="nuon-ab-kicker" href="/concepts/installs">Install</a>
            <span className="nuon-ab-branch-name">globex</span>
          </div>
          <div className="nuon-infra-components">
            <div className="nuon-ab-head">
              <a className="nuon-infra-comps-title" href="/concepts/stacks">Stack</a>
              <span className="nuon-pd-where">applied by the customer</span>
            </div>
            <a className="nuon-pd-runner" href="/concepts/runners">
              <svg className="nuon-pd-runner-mark" viewBox="0 0 34 46" fill="currentColor" aria-hidden="true">
                <Mark />
              </svg>
              <span className="nuon-pd-runner-text">
                <span className="nuon-pd-runner-name">Runner</span>
                <span className="nuon-pd-runner-note">Managed by Nuon</span>
              </span>
            </a>
          </div>
          <div className="nuon-infra-components">
            <a className="nuon-infra-comps-title" href="/concepts/sandboxes">Sandbox</a>
            <div className="nuon-infra-chips">
              <span className="nuon-infra-chip">API</span>
              <span className="nuon-infra-chip">Database</span>
              <span className="nuon-infra-chip">Storage bucket</span>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
};

export const RelationshipTree = () => {
  const Card = ({ name, file, order, isDefault, mono }) => (
    <div className="nuon-pt-card">
      <span className={mono ? "nuon-ab-branch-name" : "nuon-pt-name"}>
        {order && <span className="nuon-pt-num">{order}</span>}
        {name}
        {isDefault && <span className="nuon-pt-default">default</span>}
      </span>
      {file && <span className="nuon-pt-file">{file}</span>}
    </div>
  );
  const Installs = ({ names }) => (
    <div className="nuon-pt-installs">
      {names.map((n) => (
        <span key={n} className="nuon-pt-install">{n}</span>
      ))}
    </div>
  );
  return (
    <div className="not-prose nuon-infra nuon-pt">
      <div className="nuon-pt-legend">
        <span><i className="nuon-pt-key-repo" />Defined in your repo</span>
        <span><i className="nuon-pt-key-cust" />Runs in a customer's account</span>
      </div>
      <div className="nuon-pt-scroll">
        <div
          className="nuon-pt-tree"
          role="img"
          aria-label="App template acme has two app branches. main has install groups canary (order 1) with acme-internal and acme-staging, then customers (order 2, default) with globex, initech, and umbrella. big-customer has one install group, production, with hooli."
        >
          <div className="nuon-pt-heads">
            <a className="nuon-ab-kicker nuon-pt-h1" href="/concepts/apps">App template</a>
            <a className="nuon-ab-kicker nuon-pt-h2" href="/concepts/app-branches">App branches</a>
            <a className="nuon-ab-kicker nuon-pt-h2" href="/concepts/app-branches#install-groups">Install groups</a>
            <a className="nuon-ab-kicker" href="/concepts/installs">Installs</a>
          </div>
          <div className="nuon-pt-item nuon-pt-l1">
            <Card name="acme" file="metadata.toml" />
            <div className="nuon-pt-children">
              <div className="nuon-pt-item nuon-pt-l2">
                <Card name="main" file="branches/main.toml" mono />
                <div className="nuon-pt-children">
                  <div className="nuon-pt-item nuon-pt-l3">
                    <Card name="canary" file='tier = "canary"' order="1" />
                    <div className="nuon-pt-children">
                      <div className="nuon-pt-item"><Installs names={["acme-internal", "acme-staging"]} /></div>
                    </div>
                  </div>
                  <div className="nuon-pt-item nuon-pt-l3">
                    <Card name="customers" file="every other install" order="2" isDefault />
                    <div className="nuon-pt-children">
                      <div className="nuon-pt-item"><Installs names={["globex", "initech", "umbrella"]} /></div>
                    </div>
                  </div>
                </div>
              </div>
              <div className="nuon-pt-item nuon-pt-l2">
                <Card name="big-customer" file="branches/big-customer.toml" mono />
                <div className="nuon-pt-children">
                  <div className="nuon-pt-item nuon-pt-l3">
                    <Card name="production" order="1" isDefault />
                    <div className="nuon-pt-children">
                      <div className="nuon-pt-item"><Installs names={["hooli"]} /></div>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
};
