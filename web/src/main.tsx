import { StrictMode, useCallback, useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import './styles.css'
import { Traffic, type TrafficSettings } from './traffic'
import { FiltersForm, Groups, ImportSubscriptions, PublicCatalog, json, protocols, services, type Catalog, type Filters, type Group, type NodeState, type Outcome } from './windows'

const desktop = window as Window & { proxyflowToken?: string; exitDesktop?: () => void }
const isDesktop = Boolean(desktop.proxyflowToken)

type Section = 'Обзор' | 'Прокси' | 'Узлы и группы' | 'Подписки' | 'Маршруты' | 'Правила трафика' | 'Измерения' | 'Журнал' | 'Настройки'
type Policy = Filters & { mode?: string; allow_public?: boolean; groups?: string[]; [key: string]: unknown }
type Profile = { name: string; address: string; port: number; type: string; server_id: string; enabled: boolean; policy: Policy; auth: boolean }
type Node = { id: string; name: string; type: string; sources?: string[]; public_only: boolean }
type Route = { profile: string; mode: string; selected?: string; reserves?: string[]; since: string }
type Source = { id: number; name: string; public: boolean; updated_unix: number; next_unix?: number; state: string; nodes: number; working: number; interval_minutes: number }
type Sample = { server_id: string; at: string; ok: boolean; latency_ms?: number; down_mbps?: number; up_mbps?: number; country?: string; ip?: string }
type Log = { at: string; kind: string }
type Snapshot = {
  status: { healthy: boolean; error?: string; ports?: Record<string, string>; traffic_active: boolean; traffic_error?: string }; profiles: Profile[]; nodes: Node[];
  traffic: TrafficSettings;
  autostart: { supported: boolean; enabled: boolean; reason?: string };
  groups: Group[]; catalog: Catalog[]; outcomes: Outcome[]; nodeState: NodeState;
  routes: Record<string, Route>; sources: Source[]; samples: Sample[]; logs: Log[]; settings: Record<string, string | number | boolean>;
}

const sections: Section[] = ['Обзор', 'Прокси', 'Узлы и группы', 'Подписки', 'Маршруты', 'Правила трафика', 'Измерения', 'Журнал', 'Настройки']
const modes = ['manual', 'smart', 'fastest', 'low-latency', 'stable', 'failover', 'load-balance', 'custom']
const blank: Profile = { name: '', address: '127.0.0.1', port: 1080, type: 'mixed', server_id: '', enabled: true, policy: { mode: 'smart' }, auth: false }
const short = (value?: string) => value ? value.slice(0, 12) : '—'
const when = (value: string | number) => new Date(value).toLocaleString('ru-RU', { month: 'short', day: '2-digit', hour: '2-digit', minute: '2-digit' })
const metric = (value?: number) => value == null ? '—' : value.toFixed(1)
const endpoint = (p: Profile) => (p.address.includes(':') ? '[' + p.address + ']' : p.address) + ':' + p.port
const modeLabel: Record<string, string> = { manual: 'Выбранный узел', smart: 'Оптимальный', fastest: 'Самый быстрый', 'low-latency': 'Низкая задержка', stable: 'Стабильный', failover: 'По порядку', 'load-balance': 'Балансировка', custom: 'Свой' }

async function request<T>(token: string, path: string, init: RequestInit = {}): Promise<T> {
  const response = await fetch(path, { ...init, cache: 'no-store', headers: { Authorization: 'Bearer ' + token, 'Content-Type': 'application/json' } })
  if (!response.ok) {
    const detail = await response.json().catch(() => null) as { error?: string } | null
    if (detail?.error) throw new Error(detail.error)
    throw new Error(({ 400: 'Проверьте введённые данные.', 401: 'Сессия истекла. Выберите актуальный файл supervisor.json.', 422: 'Запрос отклонён. Проверьте настройки или состояние источника.', 429: 'Очередь занята. Повторите через несколько секунд.' } as Record<number, string>)[response.status] ?? 'Ошибка HTTP ' + response.status)
  }
  if (response.status === 204 || response.status === 202) return undefined as T
  return response.json()
}

async function snapshot(token: string): Promise<Snapshot> {
  const get = <T,>(path: string) => request<T>(token, '/api/' + path)
  const [status, inventory, routes, sources, samples, logs, settings, catalog, outcomes, nodeState, traffic, autostart] = await Promise.all([
    get<Snapshot['status']>('status'), get<{ profiles: Profile[]; servers: Node[]; groups: Group[] }>('inventory'),
    get<Snapshot['routes']>('routing'), get<Source[]>('sources'), get<Sample[]>('history'), get<Log[]>('logs'), get<Snapshot['settings']>('config'),
    get<Catalog[]>('catalog'), get<Outcome[]>('import-jobs'), get<NodeState>('node-state'),
    get<TrafficSettings>('traffic'),
    get<Snapshot['autostart']>('autostart'),
  ])
  return { status, profiles: inventory.profiles, nodes: inventory.servers, groups: inventory.groups || [], routes, sources, samples, logs, settings, catalog, outcomes: outcomes || [], nodeState, traffic, autostart }
}

function Table({ headers, children }: { headers: string[]; children: ReactNode }) {
  return <div className="table-wrap"><table><thead><tr>{headers.map(label => <th key={label} scope="col">{label}</th>)}</tr></thead><tbody>{children}</tbody></table></div>
}
function Empty({ cols, children }: { cols: number; children: ReactNode }) {
  return <tr><td className="empty" colSpan={cols}>{children}</td></tr>
}

function App() {
  const [section, setSection] = useState<Section>('Прокси')
  const [token, setToken] = useState(desktop.proxyflowToken || '')
  const [data, setData] = useState<Snapshot | null>(null)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [busy, setBusy] = useState(false)
  const [startupPending, setStartupPending] = useState<boolean | null>(null)
  const [theme, setTheme] = useState(() => localStorage.getItem('proxyflow-theme') || 'system')
  const [filter, setFilter] = useState('')
  const [sort, setSort] = useState('name')
  const [protocol, setProtocol] = useState('')
  const [nodeStatus, setNodeStatus] = useState('')
  const [group, setGroup] = useState('')
  const [nodePage, setNodePage] = useState(0)
  const [checked, setChecked] = useState<string[]>([])
  const [edit, setEdit] = useState<Profile | null>(null)
  const [policy, setPolicy] = useState('')
  const [editing, setEditing] = useState(false)
  const [suggestingPort, setSuggestingPort] = useState(false)
  const portRequest = useRef(0)

  useEffect(() => { document.documentElement.dataset.theme = theme; localStorage.setItem('proxyflow-theme', theme) }, [theme])
  const refresh = useCallback(async () => {
    if (token) setData(await snapshot(token))
  }, [token])
  useEffect(() => {
    if (!token) return
    let active = true
    let timer: number
    const poll = async () => {
      try {
        const next = await snapshot(token)
        if (active) setData(next)
      } catch (reason) {
        if (active) setError(String((reason as Error).message))
      } finally {
        if (active) timer = window.setTimeout(poll, isDesktop ? 2000 : 5000)
      }
    }
    void poll()
    return () => { active = false; window.clearTimeout(timer) }
  }, [token])

  async function connect(file: File) {
    setError('')
    try {
      const value = JSON.parse(await file.text())
      if (value.Address !== window.location.host || !/^[a-f0-9]{64}$/.test(value.Token)) throw new Error('Выберите файл сессии запущенного экземпляра ProxyFlow.')
      setData(await snapshot(value.Token))
      setToken(value.Token)
    } catch (reason) { setError((reason as Error).message) }
  }

  async function perform(path: string, init: RequestInit, message: string, success?: () => void) {
    setBusy(true)
    setError('')
    setNotice('')
    try {
      await request(token, '/api/' + path, init)
      success?.()
      setNotice(message)
      await refresh()
    } catch (reason) { setError((reason as Error).message) }
    finally { setBusy(false) }
  }

  function openEditor(profile?: Profile) {
    portRequest.current++; setSuggestingPort(false)
    setEdit(profile ?? blank)
    setEditing(Boolean(profile))
    const { mode, source, protocol, country, min_mbps, min_success, max_latency_ms, service, groups, allow_public, ...advanced } = profile?.policy || {}
    setPolicy(JSON.stringify(advanced, null, 2))
    if (!profile) void suggestPort()
  }

  async function suggestPort() {
    const requestId = ++portRequest.current
    setSuggestingPort(true)
    try {
      const { port } = await request<{port: number}>(token, '/api/free-port')
      if (requestId === portRequest.current) setEdit(current => current && { ...current, port })
    } catch (reason) {
      if (requestId === portRequest.current) setError((reason as Error).message)
    } finally {
      if (requestId === portRequest.current) setSuggestingPort(false)
    }
  }

  function saveProfile(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!edit || suggestingPort) return
    try {
      const raw = JSON.parse(policy || '{}')
      if (!raw || typeof raw !== 'object' || Array.isArray(raw)) throw new Error()
      const payload = { ...edit, policy: { ...edit.policy, ...raw } }
      void perform(editing ? 'profiles/' + encodeURIComponent(edit.name) : 'profiles', json(editing ? 'PUT' : 'POST', payload), 'Профиль сохранён', () => setEdit(null))
    } catch { setError('Политика должна быть объектом JSON.') }
  }

  const switchSection = (next: Section) => { portRequest.current++; setSuggestingPort(false); setSection(next); setFilter(''); setChecked([]); setEdit(null) }
  const lookup = new Map(data?.nodes.map(n => [n.id, n]) ?? [])
  const quality = data?.nodeState.quality || {}
  const checking = new Set(data?.nodeState.checking || [])
  const membership = data?.nodeState.membership || {}
  const importRunning = data?.outcomes.some(row => row.state === 'running' || row.state === 'queued') || false
  const state = (n: Node) => {
    if (checking.has(n.id)) return 'Проверяется'
    const sample = quality[n.id]
    if (!sample || Date.now() - Date.parse(sample.At) > 180000) return 'Ожидает проверки'
    return sample.LastOK && (!n.public_only || Date.now() - Date.parse(sample.HTTPSAt) <= 180000) ? 'Работает' : 'Недоступен'
  }
  const visibleNodes = (data?.nodes ?? []).filter(n =>
    (!group || membership[group]?.[n.id]) && (!protocol || n.type === protocol) && (!nodeStatus || state(n) === nodeStatus) &&
    [n.name, n.type, ...(n.sources ?? []), quality[n.id]?.Country || ''].join(' ').toLowerCase().includes(filter.toLowerCase())
  ).sort((a, b) => {
    if (sort === 'latency') return (quality[a.id]?.Latency || Infinity) - (quality[b.id]?.Latency || Infinity)
    if (sort === 'speed') return (quality[b.id]?.Down || 0) - (quality[a.id]?.Down || 0)
    return a.name.localeCompare(b.name)
  })

  const lastPage = Math.max(0, Math.ceil(visibleNodes.length / 100) - 1)
  const page = Math.min(nodePage, lastPage)
  useEffect(() => setNodePage(0), [filter, sort, protocol, nodeStatus, group])

  return <div className="shell">
    <aside className="rail">
      <a className="brand" href="/" aria-label="ProxyFlow"><span className="brand-mark" aria-hidden="true">pf</span>ProxyFlow</a>
      <nav aria-label="Разделы">{sections.map(item => <button key={item} aria-current={section === item ? 'page' : undefined} onClick={() => switchSection(item)}>{item}</button>)}</nav>
      <div className="rail-bottom"><span className={'indicator ' + (data?.status.healthy ? 'online' : '')}></span>{data?.status.healthy ? 'Mihomo готов' : 'Локальное управление'}</div>
    </aside>
    <main>
      <header className="page-header"><h1>{token ? section : 'Подключение к ProxyFlow'}</h1>
        {isDesktop ? <button className="ghost" onClick={() => desktop.exitDesktop?.()}>Выйти</button> : token ? <button className="ghost" onClick={() => { setToken(''); setData(null); setError(''); setNotice('') }}>Закрыть сессию</button> : null}
      </header>
      {error ? <div role="alert" className="message error">{error}</div> : null}
      {notice ? <div role="status" className="message">{notice}</div> : null}
      {token && !data && !error && <p role="status">Открываем рабочее окно…</p>}
      {data?.status.error && section === 'Прокси' && <p role="alert" className="message error">{data.status.error}</p>}
      {!token ? <section className="panel login"><h2>Файл локальной сессии</h2><p>Выполните <code>proxyflow dashboard</code>. Выберите файл <code>supervisor.json</code> из указанного каталога.</p><label className="file-button">Выбрать файл<input type="file" accept="application/json,.json" onChange={event => { const file = event.target.files?.[0]; if (file) void connect(file); event.target.value = '' }} /></label></section> : null}
      {data && section === 'Обзор' ? <>
        <div className="stats"><section><span>Движок</span><strong>{data.status.healthy ? 'Работает' : 'Недоступен'}</strong></section><section><span>Активные прокси</span><strong>{data.profiles.filter(p => p.enabled).length}</strong></section><section><span>Узлы</span><strong>{data.nodes.length}</strong></section><section><span>Подписки</span><strong>{data.sources.length}</strong></section></div>
        {data.status.error ? <p className="message error">{data.status.error}</p> : null}
        <div className="heading"><h2>Текущие соединения</h2><button className="ghost" onClick={() => switchSection('Прокси')}>Управлять профилями</button></div>
        <div className="route-board">{data.profiles.filter(p => p.enabled).map(p => <div className="route-row" key={p.name}><div><strong>{p.name}</strong><code>{endpoint(p)}</code></div><span className="route-line" aria-hidden="true"></span><div><small>{data.routes[p.name]?.mode ?? 'manual'}</small><code>{lookup.get(data.routes[p.name]?.selected ?? '')?.name ?? 'Маршрут недоступен'}</code></div></div>)}
        {data.profiles.every(p => !p.enabled) ? <p className="empty">Создайте или включите профиль, чтобы увидеть маршрут.</p> : null}</div>
      </> : null}
      {data && section === 'Прокси' ? <>
        <div className="heading"><span>{data.profiles.length > 0 ? 'Профилей · ' + data.profiles.length : ''}</span><button className="primary" onClick={() => openEditor()}>Новый профиль</button></div>
        {edit ? <form className="panel form" onSubmit={saveProfile}>
          <label>Имя<input required disabled={editing} value={edit.name} onChange={e => setEdit({ ...edit, name: e.target.value })} /></label>
          <label>Адрес<input required value={edit.address} onChange={e => setEdit({ ...edit, address: e.target.value })} /></label>
          <label>Порт<input required disabled={suggestingPort} type="number" min="1" max="65535" value={edit.port} onChange={e => setEdit({ ...edit, port: Number(e.target.value) })} /></label><button type="button" disabled={suggestingPort} onClick={() => void suggestPort()}>{suggestingPort ? 'Подбираем порт…' : 'Предложить свободный порт'}</button>
          <label>Тип<select value={edit.type} onChange={e => setEdit({ ...edit, type: e.target.value })}>{['http', 'socks5', 'mixed'].map(s => <option key={s}>{s}</option>)}</select></label>
          <label>Стратегия<select value={edit.policy.mode ?? 'manual'} onChange={e => setEdit({ ...edit, policy: { ...edit.policy, mode: e.target.value } })}>{modes.map(s => <option key={s} value={s}>{modeLabel[s]}</option>)}</select></label>
          {!editing && <label>Готовый вариант<select defaultValue="" onChange={e => {
            const preset = e.target.value
            if (preset) setEdit({...edit, name: edit.name || preset, policy: { mode: preset === 'Самый быстрый' ? 'fastest' : 'smart', country: preset === 'Германия' ? 'DE' : '', service: preset === 'ChatGPT' ? 'chatgpt' : '', allow_public: false }})
          }}><option value="">Выбрать вариант</option>{['Самый быстрый', 'Германия', 'ChatGPT', 'Только мои подписки'].map(value => <option key={value}>{value}</option>)}</select></label>}
          <label className="auth-option"><input type="checkbox" checked={Boolean(edit.policy.allow_public)} onChange={e => setEdit({...edit, policy: {...edit.policy, allow_public: e.target.checked}})} /> Разрешить публичные узлы</label>
          <label className="auth-option"><input type="checkbox" checked={edit.auth} onChange={e => setEdit({ ...edit, auth: e.target.checked })} /> Требовать учётные данные</label>
          {(edit.policy.mode ?? 'manual') === 'manual' ? <label>Сервер<select required value={edit.server_id} onChange={e => setEdit({ ...edit, server_id: e.target.value })}><option value="">Выберите сервер</option>{data.nodes.map(n => <option value={n.id} key={n.id}>{n.name}</option>)}</select></label> : <>
            <FiltersForm value={edit.policy} sources={data.sources} onChange={value => setEdit({...edit, policy: {...edit.policy, ...value}})} />
            {data.groups.length > 0 && <fieldset className="wide group-picker"><legend>Группы</legend>{data.groups.map(g => <label className="auth-option" key={g.name}>
              <input type="checkbox" checked={edit.policy.groups?.includes(g.name) || false} onChange={e => {
                const selected = edit.policy.groups || []
                setEdit({...edit, policy: {...edit.policy, groups: e.target.checked ? [...selected, g.name] : selected.filter(name => name !== g.name)}})
              }} /> {g.name}
            </label>)}</fieldset>}
            <details className="wide"><summary>Расширенные фильтры и веса</summary><textarea aria-label="Расширенные фильтры и веса в формате JSON" value={policy} onChange={e => setPolicy(e.target.value)} rows={4} /></details>
          </>}
          <div className="actions wide"><button className="primary" disabled={busy || suggestingPort}>Сохранить</button><button type="button" onClick={() => { portRequest.current++; setSuggestingPort(false); setEdit(null) }}>Отмена</button></div>
        </form> : null}
        {!data.profiles.length && <section className="panel"><h2>Подписки → группы → прокси</h2><p>Добавьте свои подписки, объедините серверы по стране, скорости или доступности сервиса и назначьте каждой категории постоянный локальный порт.</p><button onClick={() => switchSection('Подписки')}>Добавить подписки</button></section>}
        <Table headers={['Профиль', 'Адрес', 'Правило и текущий узел', 'Состояние', 'Управление']}>
          {data.profiles.map(p => <tr key={p.name}><td>{p.name}</td><td><button className="copy" title="Скопировать адрес" onClick={() => { void navigator.clipboard.writeText(endpoint(p)).then(() => setNotice('Адрес скопирован'), () => setError('Буфер обмена недоступен.')) }}>{endpoint(p)}</button><small className="cell-detail">{p.type} · Копировать адрес</small></td><td>{modeLabel[p.policy.mode || 'manual']}<small className="cell-detail">{lookup.get(data.routes[p.name]?.selected || '')?.name || '—'}{p.policy.groups?.length ? ' · ' + p.policy.groups.join(', ') : ''}{p.policy.country ? ' · ' + p.policy.country : ''}</small></td><td className="profile-state">{!p.enabled ? 'Остановлен' : data.status.ports?.[p.name] ? data.status.ports[p.name] : !data.status.healthy ? 'Запуск движка' : data.routes[p.name]?.selected ? 'Работает' : 'Трафик заблокирован: нет подходящего узла'}</td><td><div className="actions"><button onClick={() => openEditor(p)}>Настроить</button><button disabled={busy} onClick={() => void perform('profiles/' + encodeURIComponent(p.name), json('PUT', { ...p, enabled: !p.enabled }), p.enabled ? 'Прокси остановлен' : 'Прокси включён')}>{p.enabled ? 'Остановить' : 'Запустить'}</button><button disabled={busy} onClick={() => { if (window.confirm('Удалить профиль «' + p.name + '»?')) void perform('profiles/' + encodeURIComponent(p.name), json('DELETE'), 'Профиль удалён') }}>Удалить</button></div></td></tr>)}
          {data.profiles.length ? null : <Empty cols={5}>Профили ещё не созданы.</Empty>}
        </Table>
      </> : null}
      {data && section === 'Узлы и группы' ? <>
        <Groups groups={data.groups} sources={data.sources} membership={membership} chosen={checked} selected={group} onSelect={setGroup} onCreateProxy={name => {
          switchSection('Прокси'); setEditing(false); setPolicy('{}')
          setEdit({...blank, name, policy: {mode: 'smart', groups: [name]}}); void suggestPort()
        }} busy={busy} act={perform} />
        <div className="toolbar">
          <label>Поиск<input value={filter} onChange={e => setFilter(e.target.value)} /></label>
          <label>Протокол<select value={protocol} onChange={e => setProtocol(e.target.value)}><option value="">Все</option>{protocols.map(p => <option key={p}>{p}</option>)}</select></label>
          <label>Состояние<select value={nodeStatus} onChange={e => setNodeStatus(e.target.value)}><option value="">Все</option>{['Ожидает проверки', 'Проверяется', 'Работает', 'Недоступен'].map(s => <option key={s}>{s}</option>)}</select></label>
          <label>Сортировка<select value={sort} onChange={e => setSort(e.target.value)}><option value="name">Имя</option><option value="latency">Задержка</option><option value="speed">Скорость</option></select></label>
          <button disabled={busy || !checked.length || checked.length > 16} onClick={() => void perform('probes', json('POST', { ids: checked, full: true }), 'Проверка поставлена в очередь')}>Проверить выбранные</button>
          {checked.length > 16 && <small>До 16 узлов за одну проверку</small>}
        </div>
        <Table headers={['Выбор', 'Узел и источники', 'Состояние', 'Страна', 'мс', 'Мбит/с', 'Стабильность', 'Сервисы']}>
          {visibleNodes.slice(page * 100, (page + 1) * 100).map(n => {
            const q = quality[n.id]
            const status = state(n)
            return <tr key={n.id}><td><input type="checkbox" aria-label={'Выбрать ' + n.name} checked={checked.includes(n.id)} onChange={e => setChecked(e.target.checked ? [...checked, n.id] : checked.filter(id => id !== n.id))} /></td>
              <td><code>{n.name}</code><small className="cell-detail">{n.public_only ? 'Публичный' : 'Личный'} · {n.sources?.join(', ') || '—'}</small>{group && <small className="cell-detail">{membership[group]?.[n.id]}</small>}</td>
              <td>{status === 'Недоступен' ? <details><summary>{status}</summary><small>Контрольный запрос через узел не подтвердил доступность.</small></details> : status}{q && <small className="cell-detail">{when(q.At)}</small>}</td>
              <td>{q?.Country || '—'}</td><td>{metric(q?.Latency || undefined)}</td><td>{metric(q?.Down || undefined)}</td><td>{q ? Math.round(q.Success * 100) + '%' : '—'}</td><td>{q?.Services ? <details><summary>{Object.values(q.Services).filter(s => s >= 200 && s < 400).length} / {Object.keys(q.Services).length} доступны</summary>{Object.entries(q.Services).map(([key, code]) => <small className="cell-detail" key={key}>{services[key] || key}: {code ? 'HTTP ' + code : 'нет ответа'}</small>)}</details> : 'Не проверены'}</td>
            </tr>
          })}
          {visibleNodes.length === 0 && <Empty cols={8}>Узлы не найдены.</Empty>}
        </Table>
        {lastPage > 0 && <div className="actions pagination">
          <button disabled={page === 0} onClick={() => setNodePage(page - 1)}>Назад</button>
          <span>{page * 100 + 1}–{Math.min(visibleNodes.length, (page + 1) * 100)} из {visibleNodes.length}</span>
          <button disabled={page === lastPage} onClick={() => setNodePage(page + 1)}>Далее</button>
        </div>}
      </> : null}
      {data && section === 'Подписки' ? <>
        <ImportSubscriptions busy={busy} outcomes={data.outcomes} act={perform} onError={setError} />
        <PublicCatalog items={data.catalog} busy={busy || importRunning} act={perform} />
        <Table headers={['Источник', 'Тип', 'Рабочих / всего', 'Последний импорт', 'Следующее обновление', 'Управление']}>
          {data.sources.map(s => {
            const result = data.outcomes.find(row => row.name === s.name)
            const disabled = s.public && data.catalog.some(item => item.name === s.name && !item.enabled)
            return <tr key={s.id}><td>{s.name}{result?.state === 'failed' || s.state === 'refresh-failed' ? <small className="cell-detail">{result?.error || 'Обновление не удалось'}</small> : s.state === 'applying' ? <small className="cell-detail">Применяется движком</small> : result?.state === 'running' ? <small className="cell-detail">Обновляется</small> : null}</td><td>{s.public ? 'Публичный' : 'Личный'}</td><td>{s.working} / {s.nodes}</td>
              <td>{s.updated_unix ? when(s.updated_unix * 1000) : '—'}</td><td>{disabled ? 'Отключено' : s.next_unix ? when(s.next_unix * 1000) : '—'}{s.next_unix ? <details><summary>Каждые {s.interval_minutes / 60} ч · изменить</summary><form onSubmit={e => { e.preventDefault(); const minutes = Number(new FormData(e.currentTarget).get('hours')) * 60; void perform('sources/' + encodeURIComponent(s.name), json('PUT', {interval_minutes: Math.round(minutes)}), 'Интервал обновления сохранён') }}><label>Интервал, ч<input name="hours" type="number" required min="0.016667" max="720" step="any" defaultValue={s.interval_minutes / 60} /></label><button disabled={busy}>Сохранить</button></form></details> : null}</td>
              <td><div className="actions">{s.next_unix && <button disabled={busy || importRunning || disabled || s.state === 'applying'} onClick={() => void perform('import-jobs', json('POST', [{name: s.name, refresh: s.name}]), 'Обновление началось')}>Обновить</button>}
                <button disabled={busy} onClick={() => { if (window.confirm('Удалить источник «' + s.name + '»?')) void perform('sources/' + encodeURIComponent(s.name), json('DELETE'), 'Источник удалён') }}>Удалить</button></div></td>
            </tr>
          })}
          {data.sources.length === 0 && <Empty cols={6}>Подписок пока нет.</Empty>}
        </Table>
      </> : null}
      {data && section === 'Маршруты' ? <Table headers={['Профиль', 'Стратегия', 'Выбранный узел', 'Резервы', 'С момента']}>
        {Object.values(data.routes).map(r => <tr key={r.profile}><td>{r.profile}</td><td>{r.mode}</td><td><code>{lookup.get(r.selected ?? '')?.name ?? 'Заблокирован'}</code></td><td>{r.reserves?.map(id => lookup.get(id)?.name ?? short(id)).join(', ') || '—'}</td><td>{when(r.since)}</td></tr>)}
        {Object.keys(data.routes).length ? null : <Empty cols={5}>Нет активных маршрутов.</Empty>}
      </Table> : null}
      {data && section === 'Измерения' ? <Table headers={['Время', 'Узел', 'Состояние', 'Задержка, мс', 'Приём, Мбит/с', 'Отдача, Мбит/с', 'Выход']}>
        {data.samples.slice(-100).reverse().map((s, index) => <tr key={s.at + s.server_id + index}><td>{when(s.at)}</td><td><code>{lookup.get(s.server_id)?.name ?? short(s.server_id)}</code></td><td>{s.ok ? 'Доступен' : 'Ошибка'}</td><td>{metric(s.latency_ms)}</td><td>{metric(s.down_mbps)}</td><td>{metric(s.up_mbps)}</td><td>{[s.country, s.ip].filter(Boolean).join(' · ') || '—'}</td></tr>)}
        {data.samples.length ? null : <Empty cols={7}>Запустите проверку серверов, чтобы увидеть историю.</Empty>}
      </Table> : null}
      {data && section === 'Журнал' ? <Table headers={['Время', 'Событие']}>
        {data.logs.slice().reverse().map((log, index) => <tr key={log.at + index}><td>{when(log.at)}</td><td><code>{log.kind}</code></td></tr>)}
        {data.logs.length ? null : <Empty cols={2}>Событий пока нет.</Empty>}
      </Table> : null}
      {data && section === 'Правила трафика' ? <Traffic settings={data.traffic} profiles={data.profiles} active={data.status.traffic_active} error={data.status.traffic_error} busy={busy} act={perform} /> : null}
      {data && section === 'Настройки' ? <div className="panel settings">
        <h2>Автозапуск</h2>
        <label className="auth-option"><input type="checkbox" checked={startupPending ?? data.autostart.enabled} disabled={busy || startupPending !== null || !data.autostart.supported}
          onChange={event => { const enabled = event.target.checked; setStartupPending(enabled); void perform('autostart', json('PUT', { enabled }), enabled ? 'Автозапуск включён' : 'Автозапуск выключен').finally(() => setStartupPending(null)) }} />Запускать ProxyFlow при входе в Windows</label>
        <p>Прокси будут запускаться в фоне. Окно приложения можно открыть отдельно.</p>
        {data.autostart.reason && <p className="muted">{data.autostart.reason}</p>}
        <h2>Оформление</h2>
        <label>Тема<select value={theme} onChange={event => setTheme(event.target.value)}><option value="system">Системная</option><option value="light">Светлая</option><option value="dark">Тёмная</option></select></label>
        <dl>{Object.entries(data.settings).map(([key, value]) => <div key={key}><dt><code>{key}</code></dt><dd>{String(value)}</dd></div>)}</dl>
      </div> : null}
    </main>
  </div>
}

createRoot(document.getElementById('root')!).render(<StrictMode><App /></StrictMode>)
