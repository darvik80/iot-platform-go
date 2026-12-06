import { useEffect, useRef, useState } from 'react';
import { useT } from '../../i18n/I18nContext';
import { errorMsg } from '../Toast';
import { appletRpc, SAFE_CONSOLE_COMMANDS } from './protocol';

type ConsoleEntry = {
  id: number;
  line: string;
  output: string;
  isError: boolean;
  ts: string;
};

export function AppletConsole({
  deviceId,
  disabled,
}: {
  deviceId: number;
  disabled: boolean;
}) {
  const t = useT();
  const [line, setLine] = useState('');
  const [busy, setBusy] = useState(false);
  const [entries, setEntries] = useState<ConsoleEntry[]>([]);
  const [history, setHistory] = useState<string[]>([]);
  const [histIdx, setHistIdx] = useState(-1);
  const nextId = useRef(1);
  const outRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (outRef.current) {
      outRef.current.scrollTop = outRef.current.scrollHeight;
    }
  }, [entries]);

  const run = async (raw: string) => {
    const cmd = raw.trim();
    if (!cmd || disabled || busy) return;
    if (cmd.length > 300) {
      setEntries((cur) => [
        ...cur,
        {
          id: nextId.current++,
          line: cmd,
          output: t('applets.consoleTooLong'),
          isError: true,
          ts: new Date().toLocaleTimeString(),
        },
      ]);
      return;
    }
    setBusy(true);
    setHistory((cur) => (cur[cur.length - 1] === cmd ? cur : [...cur.slice(-49), cmd]));
    setHistIdx(-1);
    setLine('');
    try {
      const res = await appletRpc<{ text?: string; reply?: string } | null>(deviceId, 'cmd', { line: cmd });
      // embed historically used `reply`; STM32 / unified contract use `text`.
      const text = res.data?.text ?? res.data?.reply ?? res.message ?? 'ok';
      setEntries((cur) => [
        ...cur,
        {
          id: nextId.current++,
          line: cmd,
          output: text.replace(/\n+$/, ''),
          isError: text.startsWith('!ERR'),
          ts: new Date().toLocaleTimeString(),
        },
      ]);
    } catch (e) {
      setEntries((cur) => [
        ...cur,
        {
          id: nextId.current++,
          line: cmd,
          output: errorMsg(e),
          isError: true,
          ts: new Date().toLocaleTimeString(),
        },
      ]);
    } finally {
      setBusy(false);
    }
  };

  const onKeyDown = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      void run(line);
    } else if (e.key === 'ArrowUp' && history.length) {
      e.preventDefault();
      const idx = histIdx === -1 ? history.length - 1 : Math.max(0, histIdx - 1);
      setHistIdx(idx);
      setLine(history[idx]);
    } else if (e.key === 'ArrowDown' && histIdx !== -1) {
      e.preventDefault();
      if (histIdx >= history.length - 1) {
        setHistIdx(-1);
        setLine('');
      } else {
        const idx = histIdx + 1;
        setHistIdx(idx);
        setLine(history[idx]);
      }
    }
  };

  return (
    <div>
      <div className="d-flex flex-wrap align-items-center justify-content-between gap-2 mb-2">
        <div className="d-flex flex-wrap align-items-center gap-1">
          <span className="small muted me-1">{t('applets.consoleQuick')}:</span>
          {SAFE_CONSOLE_COMMANDS.map((cmd) => (
            <button
              key={cmd}
              type="button"
              className="btn btn-outline-secondary btn-sm py-0 px-2 mono"
              disabled={disabled || busy}
              onClick={() => void run(cmd)}
            >
              {cmd}
            </button>
          ))}
        </div>
        {!!entries.length && (
          <button
            type="button"
            className="btn btn-outline-secondary btn-sm py-0"
            onClick={() => setEntries([])}
          >
            {t('applets.consoleClear')}
          </button>
        )}
      </div>

      <div
        ref={outRef}
        className="mono small p-2 rounded border mb-2"
        style={{
          minHeight: 180,
          maxHeight: 340,
          overflowY: 'auto',
          background: 'var(--panel-inset, rgba(0,0,0,0.18))',
          whiteSpace: 'pre-wrap',
          wordBreak: 'break-word',
        }}
      >
        {!entries.length && <span className="muted">{t('applets.consoleHint')}</span>}
        {entries.map((e) => (
          <div key={e.id} className="mb-2">
            <div>
              <span className="muted">[{e.ts}] </span>
              <span className="fw-semibold">&gt; {e.line}</span>
            </div>
            <div className={e.isError ? 'text-danger' : ''}>{e.output}</div>
          </div>
        ))}
      </div>

      <div className="input-group input-group-sm">
        <input
          type="text"
          className="form-control mono"
          placeholder={t('applets.consolePlaceholder')}
          value={line}
          disabled={disabled || busy}
          onChange={(e) => setLine(e.target.value)}
          onKeyDown={onKeyDown}
        />
        <button
          type="button"
          className="btn btn-primary"
          disabled={disabled || busy || !line.trim()}
          onClick={() => void run(line)}
        >
          {busy ? '…' : t('applets.consoleRun')}
        </button>
      </div>
    </div>
  );
}
