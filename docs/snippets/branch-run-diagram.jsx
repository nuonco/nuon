export const BranchRunDiagram = ({ rows = [] }) => (
  <div className="not-prose nuon-run">
    {rows.map((row) => (
      <div key={row.title} className="nuon-run-row">
        <div className="nuon-run-head">
          <span className="nuon-run-title">{row.title}</span>
          <span className="nuon-run-note">{row.note}</span>
        </div>
        <div className="nuon-run-steps" data-cols={row.steps.length}>
          {row.steps.map((step) => (
            <div key={step.name} className="nuon-run-step" data-gate={step.gate ? "true" : "false"} data-plain={step.plain ? "true" : "false"}>
              <span className="nuon-run-name">{step.name}</span>
              <span className="nuon-run-detail">{step.detail}</span>
            </div>
          ))}
        </div>
      </div>
    ))}
  </div>
);
