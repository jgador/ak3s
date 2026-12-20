import { FileCode2, LockKeyhole } from "lucide-react";
import { useState } from "react";
import { CodeBlock, CopyButton, ExternalLinkButton, SectionHeading } from "./components";
import { docsUrl } from "./data";
import type { DashboardSnapshot } from "./types";

export function Configuration({ snapshot }: { snapshot: DashboardSnapshot }) {
  const [view, setView] = useState<"effective" | "overrides">("effective");
  const config = snapshot.configuration;
  const yaml =
    view === "effective" ? config.effectiveYaml : config.overridesYaml;

  return (
    <div className="configuration-layout">
      <section className="panel" aria-label="AK3S configuration">
        <div className="config-toolbar">
          <div className="segmented-control" role="group" aria-label="Configuration view">
            <button
              type="button"
              aria-pressed={view === "effective"}
              onClick={() => setView("effective")}
            >
              Effective configuration
            </button>
            <button
              type="button"
              aria-pressed={view === "overrides"}
              onClick={() => setView("overrides")}
            >
              Overrides ({config.overrideCount})
            </button>
          </div>
          <CopyButton key={view} text={yaml} label="Copy YAML" />
        </div>
        <div className="file-heading">
          <FileCode2 size={16} aria-hidden="true" />
          {view === "effective" ? (
            <span>Defaults merged with operator overrides</span>
          ) : (
            <code>{config.path}</code>
          )}
        </div>
        <CodeBlock code={yaml} numbered />
        <p className="panel-footer">
          <LockKeyhole size={15} aria-hidden="true" />
          <span>Read only. Sensitive values are redacted.</span>
        </p>
      </section>
      <section className="panel guidance-panel" aria-labelledby="overrides-title">
        <SectionHeading id="overrides-title" title="Edit operator overrides" />
        <p>Edit the operator file on the cluster host.</p>
        <code className="path-label">{config.path}</code>
        <p>Omit keys to inherit defaults. Mappings merge with defaults and lists replace them.</p>
        <p>Preview and apply your changes with the CLI.</p>
        <CodeBlock code={"sudo ak3s apply --dry-run\nsudo ak3s apply"} />
        <ExternalLinkButton
          className="text-link"
          href={`${docsUrl}/configuration.md`}
        >
          Configuration reference
        </ExternalLinkButton>
      </section>
    </div>
  );
}
