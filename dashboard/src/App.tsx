import {
  BookOpen,
  CircleAlert,
  CircleArrowUp,
  Github,
  LayoutDashboard,
  RefreshCw,
  SlidersHorizontal,
} from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { BrandMark, ExternalLinkButton, Status } from "./components";
import { Configuration } from "./Configuration";
import { docsUrl } from "./data";
import { Overview } from "./Overview";
import type { DashboardSnapshot, Page } from "./types";
import { Upgrade } from "./Upgrade";

const pages = [
  { id: "overview", label: "Overview", icon: LayoutDashboard },
  { id: "configuration", label: "Configuration", icon: SlidersHorizontal },
  { id: "upgrade", label: "Upgrade", icon: CircleArrowUp },
] as const;

function currentPage(): Page {
  const route = window.location.hash.replace(/^#\/?/, "");
  return pages.find((page) => page.id === route)?.id ?? "overview";
}

export function App() {
  const [page, setPage] = useState<Page>(currentPage);
  const [refreshing, setRefreshing] = useState(false);
  const [refreshMessage, setRefreshMessage] = useState("");
  const [snapshot, setSnapshot] = useState<DashboardSnapshot | null>(null);
  const [error, setError] = useState("");
  const request = useRef<AbortController | null>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const previousPage = useRef(page);
  const details = pages.find((item) => item.id === page)!;
  const clusterName = snapshot?.cluster.name?.trim() || "Not available";
  const lastRefresh = snapshot && new Date(snapshot.collectedAt).toLocaleTimeString();

  useEffect(() => {
    const onHashChange = () => setPage(currentPage());
    window.addEventListener("hashchange", onHashChange);
    return () => window.removeEventListener("hashchange", onHashChange);
  }, []);

  useEffect(() => {
    document.title = `${details.label} · AK3S`;
    if (previousPage.current !== page) {
      previousPage.current = page;
      heading.current?.focus({ preventScroll: true });
      window.scrollTo({ top: 0, behavior: "instant" });
    }
  }, [page, details.label]);

  useEffect(() => {
    void refresh();
    const timer = setInterval(() => void refresh(), 30_000);
    return () => {
      clearInterval(timer);
      request.current?.abort();
    };
  }, []);

  async function refresh() {
    request.current?.abort();
    const controller = new AbortController();
    request.current = controller;
    setRefreshing(true);
    try {
      const response = await fetch("/api/snapshot", {
        cache: "no-store",
        signal: controller.signal,
      });
      if (!response.ok) {
        throw new Error(
          "Cannot read cluster data. Check that K3s and the dashboard service account are available.",
        );
      }
      const data: DashboardSnapshot = await response.json();
      if (controller.signal.aborted) return;
      setSnapshot(data);
      setError("");
      setRefreshMessage("Live cluster data updated.");
    } catch (failure) {
      if (controller.signal.aborted) return;
      setError(
        failure instanceof Error ? failure.message : "Cannot read the local cluster.",
      );
      setRefreshMessage("Cluster refresh failed.");
    } finally {
      if (!controller.signal.aborted) setRefreshing(false);
    }
  }

  return (
    <div className="app-shell">
      <a
        className="skip-link"
        href="#main-content"
        onClick={(event) => {
          event.preventDefault();
          heading.current?.focus();
        }}
      >
        Skip to content
      </a>
      <header className="app-bar">
        <a href="#/overview" className="brand" aria-label="AK3S overview">
          <BrandMark />
          AK3S
        </a>
        <div className="app-bar-content">
          <div className="cluster-identity">
            <span>Cluster</span>
            <strong>{clusterName}</strong>
          </div>
          <div className="refresh-control">
            {snapshot && (
              <time dateTime={snapshot.collectedAt}>
                <span>Updated</span>{" "}<span>{lastRefresh}</span>
              </time>
            )}
            <button
              type="button"
              className="icon-button"
              onClick={refresh}
              disabled={refreshing}
              aria-label="Refresh cluster data"
              title={refreshing ? "Refreshing cluster data" : "Refresh cluster data"}
            >
              <RefreshCw size={18} aria-hidden="true" />
            </button>
          </div>
        </div>
      </header>
      <nav className="main-nav" aria-label="Main navigation">
        {pages.map((item) => (
          <a
            href={`#/${item.id}`}
            key={item.id}
            aria-current={page === item.id ? "page" : undefined}
          >
            <item.icon size={18} aria-hidden="true" />
            <span>{item.label}</span>
            {item.id === "upgrade" && snapshot?.upgrade.availableVersion && (
              <span className="nav-update-dot">
                <span className="sr-only"> (update available)</span>
              </span>
            )}
          </a>
        ))}
      </nav>
      <main id="main-content" className="main-content">
        <div className="page-heading">
          <h1 ref={heading} tabIndex={-1}>
            {details.label}
          </h1>
          {snapshot && <Status health={error ? "stale" : snapshot.cluster.health} chip />}
        </div>
        {error && (
          <div className="notice notice-error" role="alert">
            <CircleAlert size={18} aria-hidden="true" />
            <p>{error}{snapshot && " Showing the last successful snapshot."}</p>
          </div>
        )}
        {!snapshot && !error && (
          <div className="panel loading-state" role="status">
            Reading cluster data…
          </div>
        )}
        {snapshot && page === "overview" && <Overview snapshot={snapshot} />}
        {snapshot && page === "configuration" && (
          <Configuration snapshot={snapshot} />
        )}
        {snapshot && page === "upgrade" && <Upgrade snapshot={snapshot} />}
        <div className="sr-only" role="status">
          {refreshMessage}
        </div>
        <footer className="resource-links">
          <ExternalLinkButton href={`${docsUrl}/operations.md`} className="text-link">
            <BookOpen size={16} aria-hidden="true" />
            Documentation
          </ExternalLinkButton>
          <ExternalLinkButton href="https://github.com/jgador/ak3s" className="text-link">
            <Github size={16} aria-hidden="true" />
            GitHub
          </ExternalLinkButton>
        </footer>
      </main>
    </div>
  );
}
