import { useSearchParams } from 'react-router-dom';
import { useT } from '../i18n/I18nContext';
import { CoapPanel } from './CoapPage';
import { MqttPanel } from './MqttPage';

// Transport groups the device connection monitors. The active tab lives in the
// URL (?tab=mqtt|coap) so links and reloads keep the view.
const TABS = ['mqtt', 'coap'] as const;
type Tab = (typeof TABS)[number];

function parseTab(value: string | null): Tab {
  return value === 'coap' ? 'coap' : 'mqtt';
}

export function TransportPage() {
  const t = useT();
  const [params, setParams] = useSearchParams();
  const tab = parseTab(params.get('tab'));
  const select = (next: Tab) => setParams({ tab: next }, { replace: true });

  return (
    <div>
      <h1 className="h3 mb-1">{t('nav.transport')}</h1>
      <p className="muted small mb-3">{t('transport.description')}</p>
      <div className="nav nav-tabs mb-3" role="tablist" aria-label={t('nav.transport')}>
        {TABS.map((name, index) => (
          <button
            key={name}
            type="button"
            role="tab"
            id={`transport-tab-${name}`}
            aria-controls="transport-tabpanel"
            aria-selected={tab === name}
            tabIndex={tab === name ? 0 : -1}
            className={`nav-link${tab === name ? ' active' : ''}`}
            onClick={() => select(name)}
            onKeyDown={(event) => {
              let next = index;
              if (event.key === 'ArrowRight') next = (index + 1) % TABS.length;
              else if (event.key === 'ArrowLeft') next = (index + TABS.length - 1) % TABS.length;
              else if (event.key === 'Home') next = 0;
              else if (event.key === 'End') next = TABS.length - 1;
              else return;
              event.preventDefault();
              select(TABS[next]);
              document.getElementById(`transport-tab-${TABS[next]}`)?.focus();
            }}
          >
            {t(`nav.${name}`)}
          </button>
        ))}
      </div>
      <div id="transport-tabpanel" role="tabpanel" aria-labelledby={`transport-tab-${tab}`}>
        {/* Both panels stay mounted so a tab switch is instant and keeps the
            last data on screen; the hidden one does not poll. */}
        <div hidden={tab !== 'mqtt'}>
          <MqttPanel active={tab === 'mqtt'} />
        </div>
        <div hidden={tab !== 'coap'}>
          <CoapPanel active={tab === 'coap'} />
        </div>
      </div>
    </div>
  );
}
