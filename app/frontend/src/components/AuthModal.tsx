
import { useState, type FormEvent } from 'react';
import { FUR_COLORS, type User } from '../types/game';
import { LeaderboardTable, useLeaderboardData } from './LeaderboardTable';

interface AuthModalProps {
  onSuccess: (user: User) => void;
  onUnlockAudio: () => void;
}

export function AuthModal({ onSuccess, onUnlockAudio }: AuthModalProps) {
  const [mode, setMode] = useState<'login' | 'register'>('login');
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [furColor, setFurColor] = useState<string>(FUR_COLORS[0]);
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const {
    entries: leaderboardEntries,
    loading: leaderboardLoading,
    error: leaderboardError,
    refresh: refreshLeaderboard,
  } = useLeaderboardData(10);

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    onUnlockAudio();
    setError(null);
    setSubmitting(true);

    const endpoint = mode === 'register' ? '/register' : '/login';

    const payload: Record<string, string> = {
      username: username.trim(),
      password,
    };

    if (mode === 'register') {
      payload.furColor = furColor;
    }

    try {
      const res = await fetch(endpoint, {
        method: 'POST',
        credentials: 'include',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      });

      const data = (await res.json()) as {
        user?: User;
        error?: string;
      };

      if (!res.ok || !data.user) {
        setError(data.error || 'Authentication failed');
        return;
      }

      setPassword('');
      onSuccess(data.user);
    } catch {
      setError('Network error. Please try again.');
    } finally {
      setSubmitting(false);
    }
  };

  return (
      <div className="home">
        <header className="header">
          <div className="logo">🐰 Bunny Burrow</div>
          <span>Hop into an adventure!</span>
        </header>

        <main className="hero">
          {/* Left side: Introduction */}
          <section className="intro">
            <div className="eyebrow">YOUR NEXT BIG ADVENTURE</div>

            <h1>
              A little hop.
              <br />
              A big <span>adventure.</span>
            </h1>

            <p className="description">
              Team up in real time! Hop across platforms, summon planks
              and bouncy mushrooms as the Forest Shaman, snag the Golden
              Carrot, and dash back to the Tree Stump Nest.
            </p>

            <div className="preview">
              <div className="bunny">🐰</div>
              <div>
                <strong>Meet your new bunny!</strong>
                <p>Choose your color and join the burrow.</p>
              </div>
            </div>
          </section>

          {/* Right side: Login / registration */}
          <section className="create-card">
            <h2>{mode === 'register' ? 'Create Your Bunny' : 'Welcome Back!'}</h2>

            <p className="card-description">
              {mode === 'register'
                  ? 'Make your bunny and get ready to play!'
                  : 'Your next adventure is waiting.'}
            </p>

            <div className="auth-modes">
              <button
                  type="button"
                  className={mode === 'login' ? 'mode-active' : ''}
                  onClick={() => {
                    setMode('login');
                    setError(null);
                  }}
              >
                Login
              </button>

              <button
                  type="button"
                  className={mode === 'register' ? 'mode-active' : ''}
                  onClick={() => {
                    setMode('register');
                    setError(null);
                  }}
              >
                Create Bunny
              </button>
            </div>

            <form onSubmit={handleSubmit}>
              <label>
                Bunny Username
                <input
                    type="text"
                    required
                    minLength={3}
                    maxLength={20}
                    pattern="[A-Za-z0-9_]+"
                    placeholder="cotton_tail"
                    autoComplete="username"
                    value={username}
                    onChange={(e) => setUsername(e.target.value)}
                />
              </label>

              <label>
                Password
                <input
                    type="password"
                    required
                    minLength={6}
                    maxLength={72}
                    placeholder="Enter your password"
                    autoComplete={
                      mode === 'register' ? 'new-password' : 'current-password'
                    }
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                />
              </label>

              {mode === 'register' && (
                  <div className="color-picker">
                    <label>Choose Your Bunny's Fur Color</label>

                    <div className="colors">
                      {FUR_COLORS.map((color) => (
                          <button
                              key={color}
                              type="button"
                              className={furColor === color ? 'selected' : ''}
                              style={{ backgroundColor: color }}
                              title={color}
                              aria-label={`Select fur color ${color}`}
                              aria-pressed={furColor === color}
                              onClick={() => setFurColor(color)}
                          />
                      ))}
                    </div>
                  </div>
              )}

              {error && (
                  <div className="auth-error" role="alert">
                    {error}
                  </div>
              )}

              <button
                  type="submit"
                  disabled={submitting}
                  className="play"
              >
                {submitting
                    ? 'Hopping in...'
                    : mode === 'register'
                        ? 'Create Bunny & Play!'
                        : 'Hop In!'}
              </button>
            </form>

            <p className="footer-note">
              {mode === 'register'
                  ? 'Your adventure starts here!'
                  : "Don't have a bunny yet? Create one above!"}
            </p>
          </section>
        </main>

        <section className="home-leaderboard" aria-label="Public leaderboard">
          <div className="leaderboard-card home-leaderboard-card">
            <div className="leaderboard-top">
              <div>
                <div className="leaderboard-eyebrow">FOREST STANDINGS</div>
                <h2>🏆 Bunny Champions</h2>
                <p className="leaderboard-subtitle">
                  Top 10 players ranked by 1st-place round wins.
                </p>
              </div>

              <button
                type="button"
                className="leaderboard-refresh"
                onClick={() => void refreshLeaderboard()}
                disabled={leaderboardLoading}
              >
                {leaderboardLoading ? 'Refreshing...' : '↻ Refresh'}
              </button>
            </div>

            <LeaderboardTable
              entries={leaderboardEntries}
              loading={leaderboardLoading}
              error={leaderboardError}
            />
          </div>
        </section>

        <footer className="features">
          <div>🥕 Collect Golden Carrots</div>
          <div>🍄 Build with the Forest Shaman</div>
          <div>🐰 Play Together in Real Time</div>
        </footer>
      </div>
  );
}
