import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { I18nProvider } from "@multica/core/i18n/react";
import type { QoderConnection } from "@multica/core/runtimes/qoder";
import type { AgentRuntime } from "@multica/core/types";
import enAgents from "../../locales/en/agents.json";
import enRuntimes from "../../locales/en/runtimes.json";
import { buildRuntimeMachines } from "../../runtimes/components/runtime-machines";
import { buildRuntimeChoiceGroups } from "./runtime-choice";
import {
  RuntimeChoiceList,
  qoderChoiceState,
  type RuntimeChoiceListProps,
} from "./runtime-choice-list";

const NOW = Date.now();

function makeRuntime(overrides: Partial<AgentRuntime> = {}): AgentRuntime {
  return {
    id: "runtime-1",
    workspace_id: "ws-1",
    daemon_id: "daemon-local",
    name: "Claude (my-mac)",
    runtime_mode: "local",
    provider: "claude",
    launch_header: "",
    status: "online",
    device_info: "my-mac",
    metadata: {},
    owner_id: "me",
    visibility: "private",
    last_seen_at: new Date(NOW - 10_000).toISOString(),
    created_at: "2026-10-18T11:00:00Z",
    updated_at: "2026-10-18T11:00:00Z",
    ...overrides,
  };
}

const LOCAL_PROVIDERS = [
  "claude",
  "codex",
  "cursor",
  "gemini",
  "kimi",
  "opencode",
  "openclaw",
  "qwen",
  "kiro",
];

const runtimes = [
  ...LOCAL_PROVIDERS.map((provider) =>
    makeRuntime({ id: `local-${provider}`, provider, name: `${provider} (my-mac)` }),
  ),
  makeRuntime({
    id: "server-claude",
    daemon_id: "daemon-server",
    name: "Claude (build-01)",
    device_info: "build-01",
    owner_id: "teammate",
    visibility: "public",
  }),
];

const groups = buildRuntimeChoiceGroups(
  buildRuntimeMachines(runtimes, {
    now: NOW,
    localDaemonId: "daemon-local",
    currentUserId: "me",
  }),
  "me",
);

const unconnectedQoder: QoderConnection = {
  available: true,
  configured: false,
  name: "",
  baseUrl: "https://api.qoder.com/api/v1/cloud",
  environmentId: "",
  hasToken: false,
  repositories: [],
  enabled: false,
  status: "stopped",
  lastError: "",
  maxConcurrency: 3,
  runTimeoutMinutes: 60,
  activeRuns: 0,
  queuedRuns: 0,
};

function mount(overrides: Partial<RuntimeChoiceListProps> = {}) {
  const props: RuntimeChoiceListProps = {
    local: groups.local,
    localAvailable: true,
    localStarting: false,
    remotes: groups.remotes,
    cloud: [],
    qoder: unconnectedQoder,
    qoderState: qoderChoiceState(unconnectedQoder, false),
    qoderSelected: false,
    selectedRuntimeId: null,
    query: "",
    currentUserId: "me",
    canManage: true,
    ownerName: (id) => (id === "teammate" ? "Bohan" : null),
    onSelect: vi.fn(),
    onSelectQoder: vi.fn(),
    onConnectQoder: vi.fn(),
    onManageQoder: vi.fn(),
    onAddRemote: vi.fn(),
    ...overrides,
  };
  render(
    <I18nProvider
      locale="en"
      resources={{ en: { agents: enAgents, runtimes: enRuntimes } }}
    >
      <RuntimeChoiceList {...props} />
    </I18nProvider>,
  );
  return props;
}

afterEach(() => {
  cleanup();
});

describe("RuntimeChoiceList", () => {
  it("opens this machine, folds harnesses past six, and keeps other machines closed", () => {
    const props = mount();

    expect(screen.getByRole("button", { name: /my-mac/ })).toHaveAttribute(
      "aria-expanded",
      "true",
    );
    expect(screen.getByRole("button", { name: /^3 more:/ })).toBeInTheDocument();
    const server = screen.getByRole("button", { name: /build-01/ });
    expect(server).toHaveAttribute("aria-expanded", "false");

    fireEvent.click(screen.getByRole("button", { name: /^3 more:/ }));
    expect(screen.queryByRole("button", { name: /^3 more:/ })).not.toBeInTheDocument();

    fireEvent.click(server);
    expect(server).toHaveAttribute("aria-expanded", "true");
    fireEvent.click(screen.getByRole("button", { name: "Claude" }));
    expect(props.onSelect).toHaveBeenCalledWith("server-claude");
  });

  it("opens the machine holding the selection and warns about a teammate's account", () => {
    mount({ selectedRuntimeId: "server-claude" });

    expect(screen.getByRole("button", { name: /build-01/ })).toHaveAttribute(
      "aria-expanded",
      "true",
    );
    expect(screen.getByText(/Tasks run on Bohan's machine/)).toBeInTheDocument();
  });

  it("lets an admin connect Qoder in place, and tells a member to ask an admin", () => {
    const props = mount({ cloudServicesEnabled: true });
    fireEvent.click(screen.getByRole("button", { name: "Connect" }));
    expect(props.onConnectQoder).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("button", { name: /Qoder Cloud Agents/ })).toBeNull();

    cleanup();
    mount({ canManage: false, cloudServicesEnabled: true });
    expect(screen.queryByRole("button", { name: "Connect" })).toBeNull();
    expect(screen.getByText("Ask an admin to connect")).toBeInTheDocument();
  });

  it("keeps Qoder discoverable but unselectable without server encryption setup", () => {
    const qoder = { ...unconnectedQoder, available: false };
    const props = mount({
      qoder,
      qoderState: qoderChoiceState(qoder, false),
      cloudServicesEnabled: true,
    });
    expect(screen.getByText("Qoder Cloud Agents")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Connect" }));
    expect(props.onConnectQoder).toHaveBeenCalledOnce();
    expect(props.onSelectQoder).not.toHaveBeenCalled();
    expect(qoderChoiceState({ ...qoder, configured: true, enabled: true, status: "online" }, true))
      .toBe("not_configured");
  });

  it("groups runtimes into local computer, remote devices and cloud agents", () => {
    mount();
    expect(screen.getByText("Local computer")).toBeInTheDocument();
    expect(screen.getByText("Remote devices")).toBeInTheDocument();
    expect(screen.getByText("Cloud agents")).toBeInTheDocument();
  });

  it("shows cloud agents as coming soon until the service opens", () => {
    mount();
    expect(screen.getByText(/other cloud agents are coming soon/)).toBeInTheDocument();
    expect(screen.queryByText("Qoder Cloud Agents")).not.toBeInTheDocument();
    expect(screen.queryByText("Cursor Cloud Agents")).not.toBeInTheDocument();
  });

  it("offers a connect entry when no remote device is connected", () => {
    const props = mount({ local: null, remotes: [] });
    fireEvent.click(screen.getByRole("button", { name: "Connect a machine" }));
    expect(props.onAddRemote).toHaveBeenCalledOnce();
    expect(
      screen.getByText(/Connect a server or a tunneled computer/),
    ).toBeInTheDocument();
  });

  it("offers coming soon instead of a desktop download on web", () => {
    mount({ local: null, localAvailable: false, remotes: [] });
    expect(
      screen.queryByRole("link", { name: /Download desktop/ }),
    ).not.toBeInTheDocument();
    expect(screen.getAllByText("Coming soon").length).toBeGreaterThan(0);
  });

  it("offers WorkBuddy with its mark and entry note", () => {
    const workbuddyGroups = buildRuntimeChoiceGroups(
      buildRuntimeMachines(
        [
          makeRuntime({
            id: "local-workbuddy",
            provider: "workbuddy",
            name: "WorkBuddy (my-mac)",
          }),
        ],
        { now: NOW, localDaemonId: "daemon-local", currentUserId: "me" },
      ),
      "me",
    );
    const props = mount({ local: workbuddyGroups.local });

    const row = screen.getByRole("button", { name: /WorkBuddy/ });
    expect(row).toBeEnabled();
    expect(row.querySelector("img")).not.toBeNull();
    expect(
      screen.getByText(/desktop sign-in and membership credits/),
    ).toBeInTheDocument();

    fireEvent.click(row);
    expect(props.onSelect).toHaveBeenCalledWith("local-workbuddy");
  });

  it("says so when nothing matches the search", () => {
    mount({ query: "zzz" });
    expect(screen.getByText("Nothing matches “zzz”")).toBeInTheDocument();
  });
});
