import { useEffect, useState } from 'react';
import { api } from '../api/client';
import { useT } from '../i18n/I18nContext';

interface AutomationInfo { enabled: boolean; ready: boolean }

export function AutomationPage() {
  const t = useT();
  const [info, setInfo] = useState<AutomationInfo | null>(null);
  const [error, setError] = useState('');
  useEffect(() => {
    let live = true;
    api<AutomationInfo>('/automation')
      .then(data => { if (live) setInfo(data); })
      .catch(err => { if (live) setError(err instanceof Error ? err.message : String(err)); });
    return () => { live = false; };
  }, []);
  if (error) return <div className="automation-page"><div className="alert alert-danger m-4" role="alert">{error}</div></div>;
  if (!info?.ready) return <div className="automation-page">{info && <div className="panel m-4 mb-0"><p className="mb-0">{t(info.enabled ? 'automation.starting' : 'automation.unavailable')}</p></div>}</div>;
  return <div className="automation-page"><iframe className="automation-frame" title={t('automation.title')} src="/automation/ui/" /></div>;
}
