
import { useCallback, useEffect, useRef, useState } from 'react';
import { AuthModal } from './components/AuthModal';
import { LeaderboardPage } from './components/LeaderboardPage';
import { PhaserCanvas } from './components/PhaserCanvas';
import { ShamanBar } from './components/ShamanBar';
import { SpatialAudioEngine } from './game/audio';
import type { GameScene, GameUiCallbacks } from './game/GameScene';
import type { ConnectionStatus } from './network/socket';
import type { ItemCounts, ShamanItemType, User } from './types/game';

type AppRoute = '/' | '/leaderboard';

function routeFromLocation(): AppRoute {
  return window.location.pathname === '/leaderboard' ? '/leaderboard' : '/';
}

export function App() {
  const [route, setRoute] = useState<AppRoute>(() => routeFromLocation());
  const [username, setUsername] = useState('');
  const [displayUsername, setDisplayUsername] = useState('');
  const [furColor, setFurColor] = useState('#f8efe4');

  const [playing, setPlaying] = useState(false);
  const [authChecking, setAuthChecking] = useState(true);
  const [loggingOut, setLoggingOut] = useState(false);

  const [mapName, setMapName] = useState('Connecting...');
  const [phase, setPhase] = useState<'waiting' | 'playing' | 'intermission'>('waiting');
  const [secondsLeft, setSecondsLeft] = useState(10);
  const [roomName, setRoomName] = useState('Joining room...');
  const [roomPlayers, setRoomPlayers] = useState(0);
  const [maxPlayers, setMaxPlayers] = useState(8);

  const [connectionStatus, setConnectionStatus] =
      useState<ConnectionStatus>('connecting');

  const [selectedItem, setSelectedItem] =
      useState<ShamanItemType>('plank');

  const [itemCounts, setItemCounts] = useState<ItemCounts>({
    plank: 1,
    crate: 1,
    mushroom: 1,
    gust: 1,
    deleter: 1,
  });

  const [angleDeg, setAngleDeg] = useState(0);
  const [audioEnabled, setAudioEnabled] = useState(true);


  // Background music: lobby track while waiting/between rounds, room track during a round.
  const lobbyMusicRef = useRef<HTMLAudioElement | null>(null);
  const roomMusicRef = useRef<HTMLAudioElement | null>(null);

  useEffect(() => {
    const lobby = new Audio('/static/music/lobby.mp3');
    const room = new Audio('/static/music/room.mp3');
    lobby.loop = true;
    room.loop = true;
    lobby.volume = 0.35;
    room.volume = 0.35;
    lobbyMusicRef.current = lobby;
    roomMusicRef.current = room;

    return () => {
      lobby.pause();
      room.pause();
    };
  }, []);

  useEffect(() => {
    const lobby = lobbyMusicRef.current;
    const room = roomMusicRef.current;
    if (!lobby || !room) return;

    // No music before joining, on the leaderboard page, or when muted.
    if (!playing || !audioEnabled || route === '/leaderboard') {
      lobby.pause();
      room.pause();
      return;
    }

    const current = phase === 'playing' ? room : lobby;
    const other = phase === 'playing' ? lobby : room;

    other.pause();
    other.currentTime = 0;

    current.play().catch(() => {
      // Browsers block audio until the user clicks or presses a key, so try again then.
      const retry = () => {
        if (current.paused) current.play().catch(() => {});
      };
      window.addEventListener('pointerdown', retry, { once: true });
      window.addEventListener('keydown', retry, { once: true });
    });
  }, [playing, phase, audioEnabled, route]);



  const sceneRef = useRef<GameScene | null>(null);
  const phaseEndsAtRef = useRef<number>(Date.now() + 10000);

  const audioRef = useRef<SpatialAudioEngine>(
      new SpatialAudioEngine()
  );

  const callbacksRef = useRef<GameUiCallbacks>({});

  useEffect(() => {
    const onPopState = () => {
      setRoute(routeFromLocation());
    };

    window.addEventListener('popstate', onPopState);
    return () => window.removeEventListener('popstate', onPopState);
  }, []);

  const navigate = useCallback((nextRoute: AppRoute) => {
    if (window.location.pathname !== nextRoute) {
      window.history.pushState({}, '', nextRoute);
    }
    setRoute(nextRoute);
  }, []);

  const resetSessionState = useCallback(() => {
    setPlaying(false);
    setUsername('');
    setDisplayUsername('');
    setFurColor('#f8efe4');
    setConnectionStatus('connecting');
  }, []);

  // Restore an existing authenticated session when the page loads.
  useEffect(() => {
    let cancelled = false;

    async function restoreSession() {
      try {
        const res = await fetch('/me', {
          method: 'GET',
          credentials: 'include',
        });

        if (!res.ok) return;

        const data = (await res.json()) as { user?: User };

        if (!data.user || cancelled) return;

        setUsername(data.user.username);
        setDisplayUsername(data.user.username);
        setFurColor(data.user.furColor);
        setPlaying(true);
      } catch (error) {
        console.error('Could not restore login session:', error);
      } finally {
        if (!cancelled) {
          setAuthChecking(false);
        }
      }
    }

    restoreSession();

    return () => {
      cancelled = true;
    };
  }, []);

  // Handle successful login or registration.
  const handleAuthSuccess = useCallback((user: User) => {
    setUsername(user.username);
    setDisplayUsername(user.username);
    setFurColor(user.furColor);
    setPlaying(true);
  }, []);

  // Unlock audio after a user interaction.
  const handleUnlockAudio = useCallback(() => {
    audioRef.current.unlock();
  }, []);

  // Log out and clear the authentication cookie.
  async function handleLogout() {
    if (loggingOut) return;

    setLoggingOut(true);

    try {
      const res = await fetch('/logout', {
        method: 'POST',
        credentials: 'include',
      });

      if (!res.ok) {
        console.error('Logout failed.');
        return;
      }

      resetSessionState();
    } catch (error) {
      console.error('Logout request failed:', error);
    } finally {
      setLoggingOut(false);
    }
  }

  // Forward game events to React state.
  callbacksRef.current = {
    onRoundStart: ({ phase: nextPhase, map, roundEndsAt, remainingMs }) => {
      setPhase(nextPhase);

      if (map) {
        setMapName(map.name);
      }

      const targetEndsAt =
          remainingMs !== undefined
              ? Date.now() + remainingMs
              : roundEndsAt;

      phaseEndsAtRef.current = targetEndsAt;

      setSecondsLeft(
          Math.max(0, Math.ceil((targetEndsAt - Date.now()) / 1000))
      );
    },

    onRoundTimerUpdate: (endsAt, remainingMs) => {
      const targetEndsAt =
          remainingMs !== undefined
              ? Date.now() + remainingMs
              : endsAt;

      phaseEndsAtRef.current = targetEndsAt;

      setSecondsLeft(
          Math.max(0, Math.ceil((targetEndsAt - Date.now()) / 1000))
      );
    },

    onRoomUpdated: (room) => {
      setRoomName(room.roomName);
      setRoomPlayers(room.roomPlayers);
      setMaxPlayers(room.maxPlayers);
    },

    onSelfUsernameAssigned: (assigned) => {
      setDisplayUsername(assigned);
    },

    onConnectionStatusChanged: (status) => {
      setConnectionStatus(status);
    },

    onShamanToolChanged: (item) => {
      setSelectedItem(item);
    },

    onItemCountsChanged: (counts) => {
      setItemCounts(counts);
    },

    onShamanAngleChanged: (angle) => {
      setAngleDeg(angle);
    },
  };

  // Update the round countdown.
  useEffect(() => {
    if (!playing || route !== '/') return;

    const timer = window.setInterval(() => {
      setSecondsLeft(
          Math.max(
              0,
              Math.ceil((phaseEndsAtRef.current - Date.now()) / 1000)
          )
      );
    }, 250);

    return () => window.clearInterval(timer);
  }, [playing, route]);

  const handleSceneReady = useCallback((scene: GameScene | null) => {
    sceneRef.current = scene;
  }, []);

  function handleToggleAudio() {
    const next = !audioEnabled;

    audioRef.current.setEnabled(next);

    if (next) {
      audioRef.current.unlock();
    }

    setAudioEnabled(next);
  }

  // Wait until we know whether an existing session is available.
  if (authChecking) {
    return (
        <main className="home">
          <header className="header">
            <div className="logo">🐰 Bunny Burrow</div>
            <span>Hop into an adventure!</span>
          </header>

          <div className="loading-message">
            <h2>Getting your bunny ready...</h2>
            <p>Checking your account.</p>
          </div>
        </main>
    );
  }

  // Require login or registration before entering the game or leaderboard.
  if (!playing) {
    return (
        <AuthModal
            onSuccess={handleAuthSuccess}
            onUnlockAudio={handleUnlockAudio}
        />
    );
  }

  if (route === '/leaderboard') {
    return (
        <LeaderboardPage
            username={displayUsername || username}
            furColor={furColor}
            loggingOut={loggingOut}
            onBackToGame={() => navigate('/')}
            onLogout={handleLogout}
        />
    );
  }

  const duplicateSession = connectionStatus === 'duplicate-session';

  return (
      <main className="game-screen">
        <header className="game-header">
          <div>
            <a
                href="/"
                className="game-brand"
                aria-label="Bunny Burrow home"
                onClick={(e) => {
                  e.preventDefault();
                  navigate('/');
                }}
            >
              🐰 <strong>Bunny Burrow</strong>
            </a>
          </div>

          <div className="game-hud">
          <span>
            🏠 {roomName} ({roomPlayers}/{maxPlayers})
          </span>

            {phase === 'waiting' ? (
                <span>⏳ Waiting for players ({secondsLeft}s)</span>
            ) : (
                <>
                  <span>🌿 {mapName}</span>
                  <span>⏱ {secondsLeft}s</span>
                </>
            )}

            <span>
            <i style={{ backgroundColor: furColor }} />
              {displayUsername || username}
          </span>

            {connectionStatus !== 'connected' && (
                <span>
              🔌 {duplicateSession ? 'Already playing elsewhere' : connectionStatus}
            </span>
            )}
          </div>

          <div className="game-header-actions">
            <button
                type="button"
                className="game-nav-btn"
                onClick={() => navigate('/leaderboard')}
            >
              🏆 Leaderboard
            </button>

            <button
                className="game-audio"
                onClick={handleToggleAudio}
                type="button"
                aria-label={audioEnabled ? 'Mute audio' : 'Enable audio'}
            >
              {audioEnabled ? '🔊' : '🔇'}
            </button>

            <button
                type="button"
                className="game-logout"
                onClick={handleLogout}
                disabled={loggingOut}
            >
              {loggingOut ? 'Logging out...' : 'Log out'}
            </button>
          </div>
        </header>

        <section className="stage-wrap">
          <PhaserCanvas
              username={username}
              furColor={furColor}
              audio={audioRef.current}
              callbacksRef={callbacksRef}
              onSceneReady={handleSceneReady}
          />

          {phase === 'playing' && !duplicateSession && (
              <ShamanBar
                  selectedItem={selectedItem}
                  itemCounts={itemCounts}
                  angleDeg={angleDeg}
                  onSelectItem={(item) =>
                      sceneRef.current?.setShamanItem(item)
                  }
                  onRotate={(deg) =>
                      sceneRef.current?.rotateShamanItem(deg)
                  }
              />
          )}

          {duplicateSession && (
              <div
                  role="alertdialog"
                  aria-modal="true"
                  aria-labelledby="duplicate-session-title"
                  aria-describedby="duplicate-session-description"
                  className="duplicate-session-overlay"
              >
                <div className="duplicate-session-card">
                  <div className="duplicate-session-bunny" aria-hidden="true">
                    🐰
                  </div>

                  <div className="duplicate-session-eyebrow">
                    A LITTLE BURROW MIX-UP
                  </div>

                  <h2 id="duplicate-session-title">
                    Your burrow is already occupied!
                  </h2>

                  <p id="duplicate-session-description">
                    Your bunny is exploring in another tab. Only one adventure
                    can be active per account at a time.
                  </p>

                  <div className="duplicate-session-tip">
                    <span aria-hidden="true">🌿</span>
                    <span>
                  Close the other Bunny Burrow tab to continue your adventure
                  here.
                </span>
                  </div>

                  <button
                      type="button"
                      className="duplicate-session-refresh"
                      onClick={() => window.location.reload()}
                  >
                    I've closed the other tab — try again
                  </button>

                  <div className="duplicate-session-footnote">
                    Your account is safe. Your next hop is just one tab away.
                  </div>
                </div>
              </div>
          )}
        </section>

        <footer className="game-controls">
          <span><kbd>A</kbd> <kbd>D</kbd> Move</span>
          <span><kbd>W</kbd> / <kbd>Space</kbd> Jump</span>
          <span><kbd>F</kbd> Boop</span>
          <span><kbd>1-5</kbd> Select item</span>
          <span><kbd>Q</kbd> / <kbd>E</kbd> Rotate</span>
          <span>Click to use item</span>
        </footer>
      </main>
  );
}
