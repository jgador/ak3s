import { Box, ChevronDown, CircleArrowUp, Info } from "lucide-react";
import { useState } from "react";
import { CodeBlock, CopyButton, ExternalLinkButton, SectionHeading } from "./components";
import { docsUrl, releasesUrl, upgradeCommands } from "./data";
import type { DashboardSnapshot } from "./types";

export function Upgrade({ snapshot }: { snapshot: DashboardSnapshot }) {
  const [stepsOpen, setStepsOpen] = useState(false);
  const availableVersion = snapshot.upgrade.availableVersion;

  return (
    <>
      <section className="panel release-panel" aria-labelledby="release-title">
        <div className="panel-heading">
          <SectionHeading id="release-title" title="AK3S releases">
            <ExternalLinkButton className="button button-text" href={releasesUrl}>
              Browse releases
            </ExternalLinkButton>
          </SectionHeading>
        </div>
        <dl className="release-comparison">
          <div>
            <dt><Box size={17} aria-hidden="true" /> Last attempted release</dt>
            <dd className="release-version">{snapshot.cluster.ak3sVersion}</dd>
            <dd>K3s <code>{snapshot.cluster.k3sVersion}</code></dd>
          </div>
          <div>
            <dt><CircleArrowUp size={17} aria-hidden="true" /> Available release</dt>
            <dd className="release-version">{availableVersion ?? "Not checked"}</dd>
            <dd>
              {availableVersion
                ? "Review its pinned component versions."
                : "Check GitHub for published versions."}
            </dd>
          </div>
        </dl>
      </section>
      <section className="panel upgrade-panel" aria-labelledby="upgrade-steps-title">
        <SectionHeading
          id="upgrade-steps-title"
          title="Upgrade steps"
          description="Back up the cluster, install the target CLI, and apply its pinned versions."
        />
        <div className="upgrade-actions">
          <button
            type="button"
            className="button button-filled"
            aria-expanded={stepsOpen}
            aria-controls="upgrade-steps"
            onClick={() => setStepsOpen(!stepsOpen)}
          >
            {stepsOpen ? "Hide steps" : "View steps"}
            <ChevronDown className="disclosure-icon" size={16} aria-hidden="true" />
          </button>
          <ExternalLinkButton
            className="button button-text"
            href={`${docsUrl}/operations.md#apply-and-upgrade`}
          >
            Upgrade guide
          </ExternalLinkButton>
        </div>
        <div className="upgrade-steps" id="upgrade-steps" hidden={!stepsOpen}>
          <ol>
            <li>
              <h3>Back up the cluster</h3>
              <p>
                Back up the datastore, server token, application volumes, and
                AK3S configuration. Verify that you can restore them.
              </p>
              <ExternalLinkButton
                className="text-link"
                href={`${docsUrl}/operations.md#backups`}
              >
                Backup guide
              </ExternalLinkButton>
            </li>
            <li>
              <h3>Install the target AK3S release</h3>
              <p>
                Choose a published release and install its CLI on the
                control-plane host. The upgrade command uses the installed
                CLI’s pinned versions.
              </p>
              <ExternalLinkButton
                className="text-link"
                href="https://github.com/jgador/ak3s#install"
              >
                Release installation
              </ExternalLinkButton>
            </li>
            <li>
              <h3>Preview, apply, and check</h3>
              <p>Run each command separately on the cluster host. Review the dry-run output before upgrading.</p>
              <div className="command-heading">
                <CopyButton text={upgradeCommands} label="Copy commands" />
              </div>
              <CodeBlock code={upgradeCommands} />
            </li>
          </ol>
          <div className="notice">
            <Info size={18} aria-hidden="true" />
            <p>
              For multiple control-plane servers, upgrade one at a time and
              check readiness and etcd quorum after each.
            </p>
          </div>
        </div>
      </section>
    </>
  );
}
