import {
  Activity,
  ArrowDownToLine,
  ArrowRight,
  Box,
  Boxes,
  ChevronDown,
  CircleCheck,
  ExternalLink,
  FileText,
  Layers3,
  LockKeyhole,
  Network,
  Server,
  ShieldCheck,
  SquareTerminal,
} from "lucide-react";
import { useState } from "react";
import {
  CodeBlock,
  CopyButton,
  ExternalLinkButton,
  SectionHeading,
  Status,
} from "./components";
import type { DashboardSnapshot, InstalledComponent, ToolId } from "./types";

const toolIcons = { headlamp: Box, metrics: Activity, logs: SquareTerminal };
const componentIcons: Record<InstalledComponent["icon"], typeof Box> = {
  network: Network,
  shield: ShieldCheck,
  headlamp: Box,
  metrics: Activity,
  logs: FileText,
  collector: ArrowDownToLine,
};

export function Overview({ snapshot }: { snapshot: DashboardSnapshot }) {
  const { cluster, components, tools } = snapshot;
  const publicAccess = snapshot.access === "https";
  const sharedAccess = snapshot.access === "shared" || publicAccess;
  const [guideOpen, setGuideOpen] = useState(false);
  const [guideTool, setGuideTool] = useState<ToolId>("headlamp");
  const readyNodes = cluster.nodes.filter(
    (node) => node.health === "healthy",
  ).length;
  const healthyComponents = components.filter(
    (component) => component.health === "healthy",
  ).length;
  const selectedTool = tools.find((tool) => tool.id === guideTool) ?? tools[0];
  const headlamp = tools.find((tool) => tool.id === "headlamp");

  return (
    <>
      <dl className="panel summary-grid" aria-label="Cluster summary">
        <div>
          <dt><Boxes size={17} aria-hidden="true" /> Kubernetes</dt>
          <dd>{cluster.kubernetesVersion}</dd>
          <dd className="summary-detail">K3s <code>{cluster.k3sVersion}</code></dd>
        </div>
        <div>
          <dt><Server size={17} aria-hidden="true" /> Nodes</dt>
          <dd>{readyNodes} <span className="summary-total">/ {cluster.nodes.length} ready</span></dd>
        </div>
        <div>
          <dt><CircleCheck size={17} aria-hidden="true" /> Components</dt>
          <dd>{healthyComponents} <span className="summary-total">/ {components.length} healthy</span></dd>
        </div>
        <div>
          <dt><Layers3 size={17} aria-hidden="true" /> AK3S release</dt>
          <dd>{cluster.ak3sVersion}</dd>
          <dd className="summary-detail">
            <a className="text-link" href="#/upgrade">
              {snapshot.upgrade.availableVersion ? "Update available" : "Review upgrades"}
              <ArrowRight size={14} aria-hidden="true" />
            </a>
          </dd>
        </div>
      </dl>

      <section className="tools-section" aria-labelledby="tools-title">
        <SectionHeading id="tools-title" title="Cluster tools">
          {selectedTool && (
            <button
              type="button"
              className="button button-text"
              aria-expanded={guideOpen}
              aria-controls="connection-guide"
              onClick={() => setGuideOpen(!guideOpen)}
            >
              Connection guide
              <ChevronDown className="disclosure-icon" size={16} aria-hidden="true" />
            </button>
          )}
        </SectionHeading>
        <div className="tools-grid">
          {tools.map((tool) => {
            const Icon = toolIcons[tool.id];
            return (
              <a
                className="panel tool-card"
                key={tool.id}
                href={tool.url}
                target="_blank"
                rel="noopener noreferrer"
              >
                <span className="tool-icon"><Icon size={21} aria-hidden="true" /></span>
                <div className="tool-body">
                  <h3>{tool.name}</h3>
                  <p>{tool.description}</p>
                  <Status health={tool.health} />
                </div>
                <ExternalLink className="tool-arrow" size={16} aria-hidden="true" />
                <span className="sr-only">
                  {" "}
                  {sharedAccess
                    ? "(opens in a new tab)"
                    : "(opens in a new tab; requires a local port-forward or SSH tunnel)"}
                </span>
              </a>
            );
          })}
        </div>
        <p className="access-note">
          <LockKeyhole size={14} aria-hidden="true" />
          <span>
            {publicAccess
              ? "Dashboard, metrics, and logs share a password. Headlamp uses a Kubernetes token."
              : sharedAccess
                ? "Tools share this dashboard’s address. Headlamp uses a Kubernetes token."
                : "Use a local port-forward or SSH tunnel to reach these tools."}
          </span>
        </p>
        {selectedTool && (
          <div className="panel connection-guide" id="connection-guide" hidden={!guideOpen}>
            <SectionHeading
              title="Connect to a tool"
              description={
                sharedAccess
                  ? undefined
                  : "Run the port-forward on the cluster host. For a remote host, tunnel the same port over SSH."
              }
            />
            <div className="guide-controls">
              <div className="segmented-control" role="group" aria-label="Connection tool">
                {tools.map((tool) => (
                  <button
                    type="button"
                    key={tool.id}
                    aria-pressed={selectedTool.id === tool.id}
                    onClick={() => setGuideTool(tool.id)}
                  >
                    {tool.name}
                  </button>
                ))}
              </div>
              {!sharedAccess && (
                <CopyButton key={selectedTool.id} text={selectedTool.portForward} label="Copy command" />
              )}
            </div>
            {!sharedAccess && <CodeBlock code={selectedTool.portForward} />}
            <p className="guide-help">
              {sharedAccess ? "Open " : "Then open "}
              <ExternalLinkButton className="text-link" href={selectedTool.url}>
                {selectedTool.url}
              </ExternalLinkButton>
            </p>
            {selectedTool.id === "headlamp" && (
              <div className="headlamp-access">
                <p>Create a temporary viewer token on the cluster host and enter it in Headlamp.</p>
                <CodeBlock code="sudo ak3s headlamp-token" />
              </div>
            )}
          </div>
        )}
      </section>

      <div className="overview-details">
        <section className="panel" aria-labelledby="components-title">
          <div className="panel-heading">
            <SectionHeading id="components-title" title="Installed components" />
          </div>
          <table className="components-table">
            <thead>
              <tr>
                <th scope="col">Component</th>
                <th scope="col">Chart version</th>
                <th scope="col">Status</th>
              </tr>
            </thead>
            <tbody>
              {components.map((component) => {
                const Icon = componentIcons[component.icon];
                return (
                  <tr key={component.name}>
                    <th scope="row">
                      <div className="component-cell">
                        <span className="component-icon">
                          <Icon size={17} aria-hidden="true" />
                        </span>
                        <div>
                          <span className="component-name">{component.name}</span>
                          <span className="component-purpose">{component.purpose}</span>
                        </div>
                      </div>
                    </th>
                    <td><code>{component.chartVersion}</code></td>
                    <td><Status health={component.health} /></td>
                  </tr>
                );
              })}
              {components.length === 0 && (
                <tr><td colSpan={3}>No components reported.</td></tr>
              )}
            </tbody>
          </table>
        </section>

        <div className="details-column">
          <section className="panel" aria-labelledby="cluster-title">
            <div className="panel-heading">
              <SectionHeading id="cluster-title" title="Cluster details" />
            </div>
            <dl className="cluster-properties">
              <div>
                <dt>Cluster name</dt>
                <dd>{cluster.name?.trim() || "Not available"}</dd>
              </div>
              <div>
                <dt>Datastore</dt>
                <dd>{cluster.datastore}</dd>
              </div>
              <div>
                <dt>Configuration</dt>
                <dd>
                  <a className="text-link" href="#/configuration">
                    {snapshot.configuration.overrideCount} overrides
                    <ArrowRight size={14} aria-hidden="true" />
                  </a>
                </dd>
              </div>
              <div className="endpoint-block">
                <dt>Kubernetes API endpoint</dt>
                <dd>
                  <code>{cluster.kubernetesApiEndpoint}</code>
                  <CopyButton
                    text={cluster.kubernetesApiEndpoint}
                    label="Copy Kubernetes API endpoint"
                    compact
                  />
                </dd>
              </div>
            </dl>
          </section>
          <section className="panel" aria-labelledby="nodes-title">
            <div className="panel-heading">
              <SectionHeading id="nodes-title" title="Nodes">
                {headlamp && (
                  <ExternalLinkButton href={headlamp.url} className="text-link">
                    Headlamp
                  </ExternalLinkButton>
                )}
              </SectionHeading>
            </div>
            {cluster.nodes.map((node) => (
              <article className="node" key={node.address}>
                <div className="node-heading">
                  <Server size={18} aria-hidden="true" />
                  <div>
                    <h3>{node.name?.trim() || "Not available"}</h3>
                    <p>{node.role}</p>
                  </div>
                  <Status
                    health={node.health}
                    label={node.health === "healthy" ? "Ready" : undefined}
                  />
                </div>
                <div className="node-meta">
                  <code>{node.address}</code>
                  <span>{node.operatingSystem} · {node.architecture}</span>
                </div>
              </article>
            ))}
            {cluster.nodes.length === 0 && <p className="empty-nodes">No nodes reported.</p>}
          </section>
        </div>
      </div>
    </>
  );
}
