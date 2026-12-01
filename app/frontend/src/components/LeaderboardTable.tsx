import { useCallback, useEffect, useState } from 'react';
import type { LeaderboardEntry } from '../types/game';

interface LeaderboardResponse {
  entries?: LeaderboardEntry[];
  currentUser?: LeaderboardEntry | null;
  error?: string;
}

export function formatRank(rank: number): string {
  if (rank === 1) return '🥇 #1';
  if (rank === 2) return '🥈 #2';
  if (rank === 3) return '🥉 #3';
  return `#${rank}`;
}

export function useLeaderboardData(limit = 100) {
  const [entries, setEntries] = useState<LeaderboardEntry[]>([]);
  const [currentUser, setCurrentUser] = useState<LeaderboardEntry | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const refresh = useCallback(async () => {
    setLoading(true);
    setError(null);

    try {
      const res = await fetch(`/api/leaderboard?limit=${limit}`, {
        method: 'GET',
        credentials: 'include',
      });

      const data = (await res.json()) as LeaderboardResponse;
      if (!res.ok) {
        setError(data.error || 'Could not load leaderboard.');
        return;
      }

      setEntries((data.entries ?? []).slice(0, limit));
      setCurrentUser(data.currentUser ?? null);
    } catch {
      setError('Network error while loading leaderboard.');
    } finally {
      setLoading(false);
    }
  }, [limit]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  return { entries, currentUser, loading, error, refresh };
}

interface LeaderboardTableProps {
  entries: LeaderboardEntry[];
  loading: boolean;
  error: string | null;
  highlightUsername?: string;
  scrollable?: boolean;
}

export function LeaderboardTable({
  entries,
  loading,
  error,
  highlightUsername,
  scrollable = false,
}: LeaderboardTableProps) {
  return (
    <>
      {error && (
        <div className="leaderboard-error" role="alert">
          {error}
        </div>
      )}

      {loading && entries.length === 0 ? (
        <div className="leaderboard-empty">Loading burrow standings...</div>
      ) : entries.length === 0 ? (
        <div className="leaderboard-empty">
          No bunnies have won a round yet. Hop in and claim #1!
        </div>
      ) : (
        <div
          className={`leaderboard-table-wrap${scrollable ? ' leaderboard-table-scroll' : ''}`}
        >
          <table className="leaderboard-table">
            <thead>
              <tr>
                <th>Rank</th>
                <th>Bunny</th>
                <th>Wins</th>
              </tr>
            </thead>
            <tbody>
              {entries.map((entry) => {
                const isSelf =
                  Boolean(highlightUsername) && entry.username === highlightUsername;
                return (
                  <tr
                    key={entry.id}
                    className={isSelf ? 'leaderboard-row-self' : undefined}
                  >
                    <td className="rank-cell">{formatRank(entry.rank)}</td>
                    <td className="bunny-cell">
                      <span
                        className="leaderboard-swatch"
                        style={{ backgroundColor: entry.furColor }}
                      />
                      <span className="leaderboard-username">
                        {entry.username}
                      </span>
                      {isSelf && <span className="you-badge">You</span>}
                    </td>
                    <td className="stat-cell">🏆 {entry.firstPlaces}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </>
  );
}
