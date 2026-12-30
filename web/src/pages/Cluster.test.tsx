import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { Cluster } from "./Cluster";

const clusterMocks = vi.hoisted(() => ({
  useClusterStatus: vi.fn(),
  useClusterPeers: vi.fn(),
  useStats: vi.fn(),
}));

vi.mock("../api/hooks", () => ({
  useClusterStatus: clusterMocks.useClusterStatus,
  useClusterPeers: clusterMocks.useClusterPeers,
  useStats: clusterMocks.useStats,
  useChannels: () => ({ channels: [], loading: false, error: null }),
  useAuth: () => ({ user: { id: "u", workspace: "default" } }),
}));

describe("Cluster", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  afterEach(() => {
    vi.useRealTimers();
  });

  const mockCluster = (
    overrides?: Partial<ReturnType<typeof clusterMocks.useClusterStatus>>,
  ) => {
    clusterMocks.useClusterStatus.mockReturnValue({
      data: null,
      loading: false,
      error: null,
      refetch: vi.fn(),
      ...overrides,
    });
  };

  const mockStats = (
    overrides?: Partial<ReturnType<typeof clusterMocks.useStats>>,
  ) => {
    clusterMocks.useStats.mockReturnValue({
      data: null,
      loading: false,
      error: null,
      refetch: vi.fn(),
      ...overrides,
    });
  };

  const mockPeers = (
    overrides?: Partial<ReturnType<typeof clusterMocks.useClusterPeers>>,
  ) => {
    clusterMocks.useClusterPeers.mockReturnValue({
      data: null,
      loading: false,
      refetch: vi.fn(),
      ...overrides,
    });
  };

  it("shows the memory of each server and warns when one runs low", () => {
    const memory = (used: number) => ({ used_bytes: used * 1024 ** 2, limit_bytes: 768 * 1024 ** 2, low: used > 537 });
    mockCluster({ data: { is_clustered: true, node_id: "a", state: "leader", term: 1, peer_count: 2 } });
    mockPeers({ data: [
      { id: "a", name: "a", state: "leader", last_contact: "now", memory: memory(200), disk: { free_bytes: 33 * 1024 ** 3, total_bytes: 40 * 1024 ** 3, low: false } },
      { id: "b", name: "b", state: "follower", last_contact: "now", memory: memory(600) },
      { id: "c", name: "c", state: "follower", last_contact: "now" },
    ] });
    mockStats();
    render(<MemoryRouter><Cluster /></MemoryRouter>);
    expect(screen.getByText("200 MB of 768 MB")).toBeInTheDocument();
    expect(screen.getByText("33 GB free")).toBeInTheDocument();
    // c told nothing, b nothing about its disk.
    expect(screen.getAllByText("Unknown")).toHaveLength(3);
    expect(screen.getByRole("alert")).toHaveTextContent("b: the data needs 600 MB of 768 MB");
    expect(screen.getByRole("alert")).toHaveTextContent("No channel is told about this");
  });

  it("shows the memory of a standalone server", () => {
    mockCluster({ data: { is_clustered: false, node_id: "standalone", state: "standalone" } });
    mockPeers({ data: [{ id: "standalone", name: "standalone", state: "leader", last_contact: "now",
      memory: { used_bytes: 100 * 1024 ** 2, limit_bytes: 2 * 1024 ** 3, low: false } }] });
    mockStats();
    render(<Cluster />);
    expect(screen.getByText("Memory needed")).toBeInTheDocument();
    expect(screen.getByText("100 MB of 2 GB")).toBeInTheDocument();
  });

  it("says which servers an update has not reached", () => {
    const peers = (last: string) => ({ data: [
      { id: "a", name: "a", state: "leader", last_contact: "now", region: "eu", version: "v0.5.22" },
      { id: "b", name: "b", state: "follower", last_contact: "now", region: "eu", version: last },
    ] });
    mockCluster({ data: { is_clustered: true, node_id: "a", state: "leader", term: 1, peer_count: 1 } });
    mockStats();
    mockPeers(peers("v0.5.21"));
    const { rerender } = render(<Cluster />);
    expect(screen.getByText("v0.5.21 · eu")).toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent("The update to v0.5.22 is not finished");
    expect(screen.getByRole("status")).toHaveTextContent("Still on an older version: b.");
    mockPeers(peers("v0.5.22"));
    rerender(<Cluster />);
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
  });

  it("shows loading spinner", () => {
    mockCluster({ loading: true });
    mockPeers({ loading: true });
    mockStats({ loading: true });
    render(<Cluster />);
    expect(document.querySelector(".animate-spin")).toBeInTheDocument();
  });

  it("shows error state and retries both cluster resources", async () => {
    const refetchCluster = vi.fn().mockResolvedValue(undefined);
    const refetchPeers = vi.fn().mockResolvedValue(undefined);
    mockCluster({ loading: false, error: "Cluster unreachable", refetch: refetchCluster });
    mockPeers({ refetch: refetchPeers });
    mockStats();
    render(<Cluster />);
    expect(screen.getByText("Cluster unreachable")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /try again/i }));
    await waitFor(() => {
      expect(refetchCluster).toHaveBeenCalledOnce();
      expect(refetchPeers).toHaveBeenCalledOnce();
    });
  });

  it("renders standalone mode", () => {
    mockCluster({
      data: {
        is_clustered: false,
        node_id: "node-1",
        state: "solo",
        term: 1,
        peer_count: 0,
      },
    });
    mockPeers({ data: [] });
    mockStats({ data: { souls: { total: 5 }, judgments: { today: 42 } } });
    render(<Cluster />);

    expect(screen.getByText("Standalone")).toBeInTheDocument();
    expect(screen.getByText("42")).toBeInTheDocument();
    // One server has no list of servers, but learns how to add some.
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
    expect(screen.getByText("sudo anubis cluster init")).toBeInTheDocument();
    expect(screen.getByText("Experimental")).toBeInTheDocument();
  });

  it("renders clustered mode as leader", () => {
    mockCluster({
      data: {
        is_clustered: true,
        node_id: "leader-1",
        state: "leader",
        term: 7,
        peer_count: 3,
      },
    });
    mockPeers({
      data: [
        {
          id: "leader-1",
          name: "leader-1",
          address: "localhost",
          state: "leader",
          last_contact: "now",
        },
      ],
    });
    mockStats({ data: { souls: { total: 12 }, judgments: { today: 999 } } });
    render(<Cluster />);

    expect(screen.getByRole("cell", { name: /leader-1/ })).toBeInTheDocument();
    expect(screen.getByText("7")).toBeInTheDocument();
    expect(screen.getByText("1 of 1")).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /join cluster/i }),
    ).not.toBeInTheDocument();
    expect(screen.getByText("sudo anubis cluster token")).toBeInTheDocument();
    expect(screen.getByText("leader")).toBeInTheDocument();
  });

  it("renders clustered mode as follower", () => {
    mockCluster({
      data: {
        is_clustered: true,
        node_id: "follower-2",
        state: "follower",
        term: 7,
        peer_count: 3,
      },
    });
    mockPeers({
      data: [
        {
          id: "follower-2",
          name: "follower-2",
          address: "localhost",
          state: "follower",
          last_contact: "now",
        },
      ],
    });
    mockStats();
    render(<Cluster />);

    expect(
      screen.getByRole("cell", { name: /follower-2/ }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: /join cluster/i }),
    ).not.toBeInTheDocument();
    expect(screen.getByText("sudo anubis cluster token")).toBeInTheDocument();
    expect(screen.getByText("follower")).toBeInTheDocument();
  });

  it("counts and marks servers that do not respond", () => {
    mockCluster({ data: { is_clustered: true, node_id: "known", state: "follower", term: 2, peer_count: 1, leader: "" } });
    mockPeers({ data: [
      { id: "mystery", name: "mystery", address: "", state: "unreachable", last_contact: "later" },
      { id: "known", name: "known", address: "10.0.0.2", state: "follower", last_contact: "now" },
    ] });
    mockStats();
    render(<Cluster />);
    expect(screen.getByText("2 servers")).toBeInTheDocument();
    expect(screen.getByText("1 of 2")).toBeInTheDocument();
    expect(screen.getByText("Not responding")).toBeInTheDocument();
    expect(screen.getByText("None")).toBeInTheDocument();
  });

  it("refreshes cluster and stats on button click", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const refetchCluster = vi.fn().mockResolvedValue(undefined);
    const refetchPeers = vi.fn().mockResolvedValue(undefined);
    mockCluster({
      data: {
        is_clustered: false,
        node_id: "n1",
        state: "solo",
        term: 1,
        peer_count: 0,
      },
      refetch: refetchCluster,
    });
    mockPeers({ data: [], refetch: refetchPeers });

    render(<Cluster />);
    const refreshBtn = screen.getByLabelText("Refresh cluster status");
    await act(async () => {
      fireEvent.click(refreshBtn);
    });

    await waitFor(() => {
      expect(refetchCluster).toHaveBeenCalled();
      expect(refetchPeers).toHaveBeenCalled();
    });

    await act(async () => {
      vi.advanceTimersByTime(600);
    });
    await waitFor(() => expect(refreshBtn).not.toHaveClass("animate-spin"));
  });
});
