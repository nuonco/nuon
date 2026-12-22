export const ForkDiagram = ({ start, branches = [], end }) => {
  const box = (item) => (
    <div className="nuon-fork-box" data-tone={item.tone} data-code={item.code ? "true" : "false"}>
      <span className="nuon-fork-name">{item.name}</span>
      {item.detail && <span className="nuon-fork-detail">{item.detail}</span>}
    </div>
  );
  return (
    <div className="not-prose nuon-fork">
      {box(start)}
      <div className="nuon-fork-split">
        {branches.map((b) => (
          <span key={b.name}>{b.label && <em>{b.label}</em>}</span>
        ))}
      </div>
      <div className="nuon-fork-branches">
        {branches.map((b) => (
          <div key={b.name}>{box(b)}</div>
        ))}
      </div>
      <div className="nuon-fork-join">
        {branches.map((b) => (
          <span key={b.name} />
        ))}
      </div>
      {box(end)}
    </div>
  );
};
