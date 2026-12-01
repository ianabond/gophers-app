import {
  formatRank,
  LeaderboardTable,
  useLeaderboardData,
} from './LeaderboardTable';

interface LeaderboardPageProps {
  username: string;
  furColor: string;
  loggingOut: boolean;
  onBackToGame: () => void;
  onLogout: () => void;
}

export function LeaderboardPage({
  username,
  furColor,
  loggingOut,
  onBackToGame,
  onLogout,
}: LeaderboardPageProps) {
  const { entries, currentUser, loading, error, refresh } =
    useLeaderboardData(100);

  return (
    <main className="game-screen leaderboard-screen">
      <header className="game-header">
        <div>
          <a
            href="/"
            className="game-brand"
            aria-label="Bunny Burrow home"
            onClick={(e) => {
              e.preventDefault();
              onBackToGame();
            }}
          >
            🐰 <strong>Bunny Burrow</strong>
          </a>
        </div>

        <div className="game-hud">
          <span>🏆 Burrow Leaderboard</span>
          <span>
            <i style={{ backgroundColor: furColor }} />
            {username}
          </span>
        </div>

        <div className="game-header-actions">
          <button
            type="button"
            className="game-nav-btn"
            onClick={onBackToGame}
          >
            🎮 Back to Game
          </button>

          <button
            type="button"
            className="game-logout"
            onClick={onLogout}
            disabled={loggingOut}
          >
            {loggingOut ? 'Logging out...' : 'Log out'}
          </button>
        </div>
      </header>

      <section className="leaderboard-wrap">
        <div className="leaderboard-card">
          <div className="leaderboard-top">
            <div>
              <div className="leaderboard-eyebrow">FOREST STANDINGS</div>
              <h1>Bunny Champions</h1>
              <p className="leaderboard-subtitle">
                Top 100 players ranked by 1st-place round wins.
              </p>
            </div>

            <button
              type="button"
              className="leaderboard-refresh"
              onClick={() => void refresh()}
              disabled={loading}
            >
              {loading ? 'Refreshing...' : '↻ Refresh'}
            </button>
          </div>

          <LeaderboardTable
            entries={entries}
            loading={loading}
            error={error}
            highlightUsername={username}
            scrollable
          />

          {currentUser && (
            <div className="leaderboard-you-section" aria-label="Your ranking">
              <div className="leaderboard-you-left">
                <span className="you-badge">You</span>
                <span
                  className="leaderboard-swatch"
                  style={{ backgroundColor: currentUser.furColor }}
                />
                <span className="leaderboard-username">
                  {currentUser.username}
                </span>
              </div>
              <div className="leaderboard-you-stats">
                <span className="leaderboard-you-rank">
                  Rank {formatRank(currentUser.rank)}
                </span>
                <span className="stat-cell">🏆 {currentUser.firstPlaces}</span>
              </div>
            </div>
          )}
        </div>
      </section>
    </main>
  );
}
