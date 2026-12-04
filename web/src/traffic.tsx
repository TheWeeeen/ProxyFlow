import { useEffect, useState } from 'react'
import { json, type Action } from './windows'

type Rule = { kind: string; value: string; profile: string }
type Config = { enabled: boolean; rules: Rule[] }
export type TrafficSettings = { config: Config; permission_error: string; presets: Record<string, Rule[]> }
const kinds: Record<string, string> = { 'domain-suffix': 'Домен и поддомены', domain: 'Точный домен', 'ip-cidr': 'IP или подсеть', 'process-name': 'Имя процесса' }

export function Traffic({ settings, profiles, active, error, busy, act }: {
  settings: TrafficSettings; profiles: { name: string; enabled: boolean }[]; active: boolean; error?: string; busy: boolean; act: Action;
}) {
  const [draft, setDraft] = useState<Config>(settings.config)
  const [dirty, setDirty] = useState(false)
  const [profile, setProfile] = useState('')
  const [kind, setKind] = useState('domain-suffix')
  const [value, setValue] = useState('')
  const chosen = profile || profiles[0]?.name || ''
  useEffect(() => { if (!dirty) setDraft(settings.config) }, [settings.config, dirty])
  function change(config: Config) { setDirty(true); setDraft(config) }
  function add(rules: Rule[]) {
    const next = [...draft.rules]
    for (const rule of rules) {
      const index = next.findIndex(old => old.kind === rule.kind && old.value.toLowerCase() === rule.value.toLowerCase())
      if (index >= 0) next[index] = rule
      else next.push(rule)
    }
    change({ ...draft, rules: next })
  }
  function move(index: number, direction: number) {
    const next = [...draft.rules]
    ;[next[index], next[index + direction]] = [next[index + direction], next[index]]
    change({ ...draft, rules: next })
  }
  return <>
    <div className="panel">
      <h2>Выборочный прокси для приложений и сайтов</h2>
      <p>Совпадения с правилами идут через выбранный профиль. Остальной трафик идёт напрямую. Настраивать прокси в Discord или браузере не требуется.</p>
      <p>TUN создаёт виртуальный адаптер, временно меняет маршруты и перехватывает обычные DNS-запросы. На Windows запустите ProxyFlow от имени администратора. Закрытие ProxyFlow отключает TUN.</p>
      <p role="status">{active ? 'TUN активен' : settings.config.enabled ? 'TUN ожидает применения' : 'TUN выключен'}</p>
      {(error || settings.permission_error) && <p className="message error">{error || settings.permission_error}</p>}
      <label className="auth-option"><input type="checkbox" checked={draft.enabled} disabled={busy || (!draft.enabled && Boolean(settings.permission_error))} onChange={event => change({ ...draft, enabled: event.target.checked })} />Включить выборочный TUN</label>
      <div className="actions">
        <button disabled={busy || !dirty || (draft.enabled && !draft.rules.length)} onClick={() => void act('traffic', json('PUT', draft), 'Правила трафика сохранены', () => setDirty(false))}>Сохранить правила</button>
        <button disabled={busy || !dirty} onClick={() => { setDirty(false); setDraft(settings.config) }}>Отменить изменения</button>
        {settings.config.enabled && <button disabled={busy} onClick={() => void act('traffic', json('PUT', { ...settings.config, enabled: false }), 'TUN отключён', () => { setDirty(false); setDraft({ ...settings.config, enabled: false }) })}>Отключить TUN</button>}
      </div>
      <p className="muted">Правила проверяются сверху вниз до первого совпадения. Если профиль остановлен или не имеет рабочего узла, совпавший трафик блокируется. Голос Discord и QUIC требуют поддержки UDP у выбранного сервера. Для начала используйте один TUN/VPN одновременно.</p>
    </div>
    <form className="panel form" onSubmit={event => { event.preventDefault(); add([{ kind, value: value.trim(), profile: chosen }]); setValue('') }}>
      <label>Прокси-профиль<select aria-label="Прокси-профиль" value={chosen} onChange={event => setProfile(event.target.value)} required>{!profiles.length && <option value="">Сначала создайте профиль</option>}{profiles.map(p => <option key={p.name} value={p.name}>{p.name}{p.enabled ? '' : ' (остановлен)'}</option>)}</select></label>
      <label>Тип правила<select aria-label="Тип правила" value={kind} onChange={event => setKind(event.target.value)}>{Object.entries(kinds).map(([key, label]) => <option key={key} value={key}>{label}</option>)}</select></label>
      <label>Домен, IP или процесс<input value={value} onChange={event => setValue(event.target.value)} placeholder={kind === 'ip-cidr' ? '203.0.113.0/24' : kind === 'process-name' ? 'Discord.exe' : 'example.com'} required maxLength={253} /></label>
      <button disabled={busy || !chosen || !value.trim()}>Добавить правило</button>
      <div className="actions wide">{Object.entries(settings.presets).map(([name, rules]) => <button key={name} type="button" disabled={busy || !chosen} onClick={() => add(rules.map(rule => ({ ...rule, profile: chosen })))}>Добавить {name}</button>)}</div>
      <p className="wide muted">Наборы можно редактировать. Зашифрованный DNS, ECH и уже открытые соединения могут мешать определению домена. После включения перезапустите приложение; при необходимости добавьте правило процесса.</p>
    </form>
    <div className="panel table-wrap"><table><thead><tr><th>Тип</th><th>Значение</th><th>Профиль</th><th>Порядок</th></tr></thead><tbody>
      {!draft.rules.length && <tr><td colSpan={4}>Добавьте Discord, YouTube или своё правило.</td></tr>}
      {draft.rules.map((rule, index) => <tr key={index}><td>{kinds[rule.kind]}</td><td><code>{rule.value}</code></td><td>{rule.profile}</td><td><div className="actions">
        <button disabled={busy || index === 0} aria-label={`Поднять правило ${index + 1}`} onClick={() => move(index, -1)}>↑</button>
        <button disabled={busy || index === draft.rules.length - 1} aria-label={`Опустить правило ${index + 1}`} onClick={() => move(index, 1)}>↓</button>
        <button disabled={busy} aria-label={`Удалить правило ${index + 1}`} onClick={() => change({ ...draft, rules: draft.rules.filter((_, i) => i !== index) })}>Удалить</button>
      </div></td></tr>)}
    </tbody></table></div>
  </>
}
