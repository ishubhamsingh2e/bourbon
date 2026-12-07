import React, { useEffect, useRef, useState } from 'react';

interface ChatMessage {
  id: string;
  room_code: string;
  sender: string;
  body: string;
  created_at: string;
}

interface RoomSession {
  code: string;
  token: string;
  displayName: string;
}

export default function App() {
  const [session, setSession] = useState<RoomSession | null>(null);
  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [error, setError] = useState<string>('');
  const [connected, setConnected] = useState<boolean>(false);

  const [createName, setCreateName] = useState('Host');
  const [createPassword, setCreatePassword] = useState('');

  const [joinName, setJoinName] = useState('Guest');
  const [joinCode, setJoinCode] = useState('');
  const [joinPassword, setJoinPassword] = useState('');

  const [draft, setDraft] = useState('');
  const bottomRef = useRef<HTMLDivElement | null>(null);

  useEffect(() => {
    if (!session) {
      setConnected(false);
      return;
    }

    const url = `/api/rooms/${encodeURIComponent(session.code)}/stream?token=${encodeURIComponent(session.token)}`;
    const es = new EventSource(url);

    es.onopen = () => setConnected(true);
    es.onerror = () => setConnected(false);
    es.addEventListener('message', (evt) => {
      try {
        const incoming = JSON.parse((evt as MessageEvent).data) as ChatMessage;
        setMessages((prev) => (prev.some((m) => m.id === incoming.id) ? prev : [...prev, incoming]));
      } catch {
        // Ignore malformed payloads on the stream
      }
    });

    return () => {
      es.close();
      setConnected(false);
    };
  }, [session]);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages.length]);

  async function handleCreateRoom(e: React.FormEvent) {
    e.preventDefault();
    setError('');

    try {
      const res = await fetch('/api/rooms', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          display_name: createName,
          password: createPassword,
        }),
      });
      const data = await res.json();
      if (!res.ok) {
        setError(data.error || data.detail || 'Could not create room.');
        return;
      }
      setMessages(Array.isArray(data.messages) ? data.messages : []);
      setSession({
        code: data.code,
        token: data.token,
        displayName: data.display_name,
      });
      setCreatePassword('');
    } catch {
      setError('Network error creating room.');
    }
  }

  async function handleJoinRoom(e: React.FormEvent) {
    e.preventDefault();
    setError('');
    const normalizedCode = joinCode.trim().toUpperCase();

    try {
      const res = await fetch(`/api/rooms/${encodeURIComponent(normalizedCode)}/join`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          display_name: joinName,
          password: joinPassword,
        }),
      });
      const data = await res.json();
      if (!res.ok) {
        setError(data.error || data.detail || 'Failed joining room.');
        return;
      }
      setMessages(Array.isArray(data.messages) ? data.messages : []);
      setSession({
        code: data.code,
        token: data.token,
        displayName: data.display_name,
      });
      setJoinPassword('');
    } catch {
      setError('Network error joining room.');
    }
  }

  async function handleSendMessage(e: React.FormEvent) {
    e.preventDefault();
    if (!session || !draft.trim()) {
      return;
    }
    setError('');

    try {
      const res = await fetch(`/api/rooms/${encodeURIComponent(session.code)}/messages`, {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Authorization: `Bearer ${session.token}`,
        },
        body: JSON.stringify({ body: draft }),
      });
      const data = await res.json();
      if (!res.ok) {
        setError(data.error || data.detail || 'Could not send message.');
        return;
      }
      setDraft('');
      setMessages((prev) => (prev.some((m) => m.id === data.id) ? prev : [...prev, data]));
    } catch {
      setError('Network error sending message.');
    }
  }

  function handleLeave() {
    setSession(null);
    setMessages([]);
    setError('');
  }

  if (!session) {
    return (
      <main className="shell">
        <header className="header">
          <h1>Bourbon Realtime Chat</h1>
        </header>
        {error ? <p role="alert"><strong>{error}</strong></p> : null}
        <section className="columns">
          <form onSubmit={handleCreateRoom} className="stack">
            <h2>Generate Random Room</h2>
            <label className="field">
              <span>Your Name</span>
              <input
                type="text"
                value={createName}
                onChange={(e) => setCreateName(e.target.value)}
                required
              />
            </label>
            <label className="field">
              <span>Set Room Password (min 3 chars)</span>
              <input
                type="password"
                value={createPassword}
                onChange={(e) => setCreatePassword(e.target.value)}
                minLength={3}
                required
              />
            </label>
            <button type="submit">Create Room</button>
          </form>

          <form onSubmit={handleJoinRoom} className="stack">
            <h2>Join Existing Room</h2>
            <label className="field">
              <span>Your Name</span>
              <input
                type="text"
                value={joinName}
                onChange={(e) => setJoinName(e.target.value)}
                required
              />
            </label>
            <label className="field">
              <span>Room Code</span>
              <input
                type="text"
                value={joinCode}
                onChange={(e) => setJoinCode(e.target.value.toUpperCase())}
                placeholder="e.g. A7K9P2"
                required
              />
            </label>
            <label className="field">
              <span>Room Password</span>
              <input
                type="password"
                value={joinPassword}
                onChange={(e) => setJoinPassword(e.target.value)}
                required
              />
            </label>
            <button type="submit">Join Room</button>
          </form>
        </section>
      </main>
    );
  }

  return (
    <main className="shell">
      <header className="header">
        <div className="stack">
          <strong>Room: {session.code}</strong>
          <small>
            You: {session.displayName} | Stream: {connected ? 'connected (SSE)' : 'reconnecting...'}
          </small>
        </div>
        <button type="button" onClick={handleLeave}>
          Leave Room
        </button>
      </header>
      <hr />
      {error ? <p role="alert"><strong>{error}</strong></p> : null}
      <section className="messages" aria-live="polite">
        {messages.length === 0 ? (
          <p><small>No messages yet. Share code {session.code} and password to chat live.</small></p>
        ) : (
          messages.map((m) => (
            <div key={m.id}>
              <strong>{m.sender}:</strong> <span>{m.body}</span>
            </div>
          ))
        )}
        <div ref={bottomRef} />
      </section>
      <form onSubmit={handleSendMessage} className="row">
        <input
          type="text"
          className="grow"
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          placeholder="Write a message..."
          required
        />
        <button type="submit">Send</button>
      </form>
    </main>
  );
}
