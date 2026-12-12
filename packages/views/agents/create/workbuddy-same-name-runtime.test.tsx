// @vitest-environment jsdom

import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { I18nProvider } from "@multica/core/i18n/react";
import { buildCreateAgentRequest, EMPTY_AGENT_DRAFT } from "@multica/core/agents";
import type { AgentRuntime } from "@multica/core/types";
import enAgents from "../../locales/en/agents.json";
import enRuntimes from "../../locales/en/runtimes.json";
import { buildRuntimeMachines } from "../../runtimes/components/runtime-machines";
import { buildRuntimeChoiceGroups } from "./runtime-choice";
import { RuntimeChoiceList } from "./runtime-choice-list";

afterEach(cleanup);

function workBuddyRuntime(
  status: "online" | "offline",
  overrides: Partial<AgentRuntime> = {},
): AgentRuntime {
  const lastSeen = new Date(
    Date.now() - (status === "online" ? 500 : 86_400_000),
  ).toISOString();
  return {
    id: `wb-${status}`,
    daemon_id: `device-${status}`,
    workspace_id: "ws-qa",
    name: "WorkBuddy (qa-mac)",
    provider: "workbuddy",
    device_info: "qa-mac",
    status,
    owner_id: "tester",
    runtime_mode: "local",
    visibility: "private",
    launch_header: "",
    metadata: { version: "2.181.0" },
    last_seen_at: lastSeen,
    created_at: lastSeen,
    updated_at: lastSeen,
    ...overrides,
  };
}

const ORDERS = {
  "online-only": [workBuddyRuntime("online")],
  "online-first": [workBuddyRuntime("online"), workBuddyRuntime("offline")],
  "offline-first": [workBuddyRuntime("offline"), workBuddyRuntime("online")],
};

describe.each(["web", "desktop"] as const)(
  "WorkBuddy with a same-name stale registration (%s)",
  (client) => {
    it.each(Object.entries(ORDERS))(
      "selects the online runtime and keeps both records visible (%s order)",
      (_order, rows) => {
        const desktop = client === "desktop";
        const machines = buildRuntimeMachines(rows, {
          now: Date.now(),
          currentUserId: "tester",
          ensureLocalMachine: desktop,
          localMachineName: desktop ? "qa-mac" : null,
          localDaemonId: desktop ? "device-online" : null,
        });
        const groups = buildRuntimeChoiceGroups(machines, "tester");
        const devices = [...(groups.local ? [groups.local] : []), ...groups.remotes];
        const available = devices.flatMap((device) =>
          device.harnesses.map((option) => option.runtime.id),
        );

        // Every registration stays reachable; the online one is the choice.
        expect(available.sort()).toEqual(rows.map((row) => row.id).sort());

        const onSelect = vi.fn();
        render(
          <I18nProvider
            locale="en"
            resources={{ en: { agents: enAgents, runtimes: enRuntimes } }}
          >
            <RuntimeChoiceList
              local={groups.local}
              localAvailable={desktop}
              localStarting={false}
              remotes={groups.remotes}
              cloud={[]}
              qoder={null}
              qoderState={null}
              qoderSelected={false}
              selectedRuntimeId={null}
              query="workbuddy"
              currentUserId="tester"
              canManage={false}
              ownerName={() => null}
              onSelect={onSelect}
              onSelectQoder={vi.fn()}
              onConnectQoder={vi.fn()}
              onManageQoder={vi.fn()}
              onAddRemote={vi.fn()}
            />
          </I18nProvider>,
        );

        const harnessRows = screen
          .getAllByRole("button")
          .filter(
            (button) =>
              button.textContent?.includes("WorkBuddy") &&
              !button.hasAttribute("aria-expanded"),
          );
        for (const row of harnessRows) fireEvent.click(row);

        const requests = onSelect.mock.calls
          .map(([runtimeId]) =>
            buildCreateAgentRequest({
              draft: {
                ...EMPTY_AGENT_DRAFT,
                name: "QA sample",
                model: "hy4flash-free",
                runtimeId,
              },
              runtimeId,
              runtimeProvider: rows.find((row) => row.id === runtimeId)?.provider,
            }),
          )
          .map(({ runtime_id, model }) => ({ runtime_id, model }));
        expect(requests).toEqual([
          { runtime_id: "wb-online", model: "hy4flash-free" },
        ]);
      },
    );
  },
);
