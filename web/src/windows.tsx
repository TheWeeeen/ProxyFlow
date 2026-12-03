import { useState, type FormEvent } from 'react'

export type Filters = {
  source?: string; protocol?: string; country?: string; service?: string;
  min_mbps?: number; min_success?: number; max_latency_ms?: number;
}
export type Group = { name: string; parent?: string; nodes?: string[]; dynamic: boolean; working: boolean; filter: Filters }
export type Catalog = { name: string; url: string; enabled: boolean }
export type Outcome = { name: string; state: string; error?: string; accepted: number; rejected: number; duplicates: number; filtered: number }
export type Quality = { At: string; HTTPSAt: string; Success: number; Latency: number; Down: number; Failures: number; LastOK: boolean; Country: string; Services?: Record<string, number> }
export type NodeState = { checking: string[] | null; quality: Record<string, Quality>; membership: Record<string, Record<string, string>> }
export type SourceSummary = { name: string; public: boolean }
export type Action = (path: string, init: RequestInit, message: string, success?: () => void) => Promise<void>

export const json = (method: string, body?: unknown): RequestInit => ({ method, body: body === undefined ? undefined : JSON.stringify(body) })
export const protocols = ['vless', 'vmess', 'ss', 'trojan', 'hysteria2', 'tuic', 'wireguard', 'openvpn', 'anytls', 'http', 'socks5']
export const services: Record<string, string> = { github: 'GitHub', google: 'Google', youtube: 'YouTube', chatgpt: 'ChatGPT', custom: 'Свой HTTPS-адрес' }
const blankGroup: Group = {name: '', dynamic: false, working: false, filter: {}}

export function FiltersForm({ value, onChange, sources }: { value: Filters; onChange: (value: Filters) => void; sources: SourceSummary[] }) {
  return <>
    <label>Источник<select value={value.source || ''} onChange={e => onChange({...value, source: e.target.value})}>
      <option value="">Все источники</option><option value="manual">Вставленные узлы CLI</option>
      {sources.map(s => <option key={s.name}>{s.name}</option>)}
    </select></label>
    <label>Протокол<select value={value.protocol || ''} onChange={e => onChange({...value, protocol: e.target.value})}>
      <option value="">Все протоколы</option>{protocols.map(p => <option key={p}>{p}</option>)}
    </select></label>
    <label>Доступность сервиса<select value={value.service || ''} onChange={e => onChange({...value, service: e.target.value})}>
      <option value="">Любой сервис</option>{Object.entries(services).map(([key, label]) => <option key={key} value={key}>{label}</option>)}
    </select></label>
    <label>Страна выхода<input placeholder="Например, DE" maxLength={2} value={value.country || ''} onChange={e => onChange({...value, country: e.target.value.toUpperCase()})} /></label>
    <label>Задержка до, мс<input type="number" min="0" step="any" value={value.max_latency_ms || ''} onChange={e => onChange({...value, max_latency_ms: Number(e.target.value)})} /></label>
    <label>Скорость от, Мбит/с<input type="number" min="0" step="any" value={value.min_mbps || ''} onChange={e => onChange({...value, min_mbps: Number(e.target.value)})} /></label>
    <label>Успешные проверки от, %<input type="number" min="0" max="100" step="any" value={value.min_success ? Math.round(value.min_success * 1000) / 10 : ''} onChange={e => onChange({...value, min_success: Number(e.target.value) / 100})} /></label>
  </>
}

export function Groups({ groups, membership, sources, chosen, selected, onSelect, onCreateProxy, busy, act }: {
  groups: Group[]; membership: NodeState['membership']; sources: SourceSummary[];
  chosen: string[]; selected: string; onSelect: (value: string) => void; onCreateProxy: (group: string) => void; busy: boolean; act: Action;
}) {
  const [edit, setEdit] = useState<Group | null>(null)
  const [isNew, setIsNew] = useState(false)
  function open(group?: Group) {
    setEdit(group || {...blankGroup, nodes: chosen})
    setIsNew(!group)
  }
  return <section className="panel group-panel">
    <div className="heading"><h2>Группы</h2><button onClick={() => open()}>Новая группа</button></div>
    {groups.length > 0 && <div className="group-list">
      <button aria-pressed={!selected} onClick={() => onSelect('')}>Все узлы</button>
      {groups.map(g => <div className="actions" key={g.name}>
        <button aria-pressed={selected === g.name} onClick={() => onSelect(g.name)}>{g.parent ? g.parent + ' / ' : ''}{g.name} · {Object.keys(membership[g.name] || {}).length}</button>
        <button onClick={() => onCreateProxy(g.name)}>Создать прокси</button>
        <button onClick={() => open(g)} aria-label={'Настроить ' + g.name}>Настроить</button>
      </div>)}
    </div>}
    {edit && <form className="form group-editor" onSubmit={e => {
      e.preventDefault()
      if (isNew && groups.some(g => g.name === edit.name)) {
        const field = e.currentTarget.elements.namedItem('group-name') as HTMLInputElement
        field.setCustomValidity('Группа с таким именем уже существует')
        field.reportValidity()
        return
      }
      void act('groups', json('PUT', edit), 'Группа сохранена', () => { onSelect(edit.name); setEdit(null) })
    }}>
      <label>Имя<input name="group-name" required maxLength={64} disabled={!isNew} value={edit.name} onChange={e => {
        e.target.setCustomValidity(''); setEdit({...edit, name: e.target.value})
      }} /></label>
      <label>Родительская группа<select value={edit.parent || ''} onChange={e => setEdit({...edit, parent: e.target.value})}>
        <option value="">Без родительской группы</option>
        {groups.filter(g => g.name !== edit.name).map(g => <option key={g.name}>{g.name}</option>)}
      </select></label>
      <label className="auth-option"><input type="checkbox" checked={edit.dynamic} onChange={e => setEdit({...edit, dynamic: e.target.checked})} /> Добавлять по фильтрам</label>
      {edit.dynamic && <>
        <FiltersForm value={edit.filter} sources={sources} onChange={filter => setEdit({...edit, filter})} />
        <label className="auth-option"><input type="checkbox" checked={edit.working} onChange={e => setEdit({...edit, working: e.target.checked})} /> Только работающие</label>
      </>}
      <div className="actions wide"><span>{edit.nodes?.length || 0} выбрано вручную</span>
        <button type="button" onClick={() => setEdit({...edit, nodes: chosen})}>Взять отмеченные в списке ({chosen.length})</button>
      </div>
      <div className="actions wide"><button className="primary" disabled={busy}>Сохранить</button><button type="button" onClick={() => setEdit(null)}>Отмена</button>
        {!isNew && <button type="button" disabled={busy} onClick={() => {
          if (window.confirm('Удалить группу «' + edit.name + '»?')) void act('groups/' + encodeURIComponent(edit.name), json('DELETE'), 'Группа удалена', () => { onSelect(''); setEdit(null) })
        }}>Удалить</button>}
      </div>
    </form>}
  </section>
}

export function ImportSubscriptions({ busy, outcomes, act, onError }: { busy: boolean; outcomes: Outcome[]; act: Action; onError: (error: string) => void }) {
  const [files, setFiles] = useState<File[]>([])
  const [name, setName] = useState('')
  const [hours, setHours] = useState(24)
  const [text, setText] = useState('')
  const running = outcomes.some(r => r.state === 'queued' || r.state === 'running')
  async function submit(e: FormEvent) {
    e.preventDefault()
    if (files.some(f => f.size > 4 * 1024 * 1024)) { onError('Размер одного файла ограничен 4 МиБ.'); return }
    try {
      const inputs = []
      const urls = new Set<string>()
      const parse = (value: string) => {
        const lines = value.trim().split(/\r?\n/)
        const list = lines.some(line => /^(?:[\w+.-]+:\/\/|\s*#)/.test(line.trim()))
        const nodes = list ? lines.filter(line => {
          const row = line.trim()
          if (/^https:\/\/\S+$/i.test(row)) {
            const address = new URL(row)
            if (!address.username && (!address.port || address.port === '443')) { urls.add(row); return false }
          }
          return true
        }).join('\n') : value
        if (nodes.trim() && (!list || nodes.split('\n').some(line => line.trim() && !line.trim().startsWith('#')))) inputs.push({data: nodes})
      }
      parse(text)
      for (const file of files) parse(await file.text())
      for (const url of urls) inputs.push({url, interval_minutes: Math.round(hours * 60)})
      if (!inputs.length || inputs.length > 32) { onError('Добавьте от 1 до 32 источников за один импорт.'); return }
      if (name.trim() && inputs.length === 1) Object.assign(inputs[0], {name: name.trim()})
      await act('import-jobs', json('POST', inputs), 'Импорт начался', () => { setText(''); setFiles([]); setName('') })
    } catch {
      onError('Не удалось прочитать выбранный файл.')
    }
  }
  return <>
    <form className="panel import" onSubmit={e => { void submit(e) }}>
      <div className="form wide">
        <label>Имя источника<input maxLength={64} value={name} onChange={e => setName(e.target.value)} placeholder="Необязательно, для одного источника" /></label>
        <label>Обновлять подписки каждые, ч<input type="number" min="0.016667" max="720" step="any" required value={hours} onChange={e => setHours(Number(e.target.value))} /></label>
      </div>
      <label>Ссылки на подписки и узлы<textarea value={text} onChange={e => setText(e.target.value)} autoComplete="off" rows={4} placeholder="Вставьте ссылки по одной на строку либо целую конфигурацию" /></label>
      <div className="actions">
        <label className="file-button">Выбрать файлы<input type="file" multiple accept=".txt,.yaml,.yml,.json,.conf,.ovpn" onChange={e => { setFiles(Array.from(e.target.files || [])); e.target.value = '' }} /></label>
        {files.length > 0 && <span>Файлов выбрано · {files.length}</span>}
        <button className="primary" disabled={busy || running || (!text.trim() && !files.length)}>Импортировать</button>
      </div>
    </form>
    <p className="hint">Поддерживаются URI, Base64, Clash/Mihomo, sing-box, WireGuard .conf и OpenVPN .ovpn со встроенными сертификатами. Настройки сети ОС не меняются.</p>
    {outcomes.length > 0 && <section className="panel batch" aria-label="Результаты импорта">
      <div className="heading"><h2>Результаты импорта</h2><span role="status">{outcomes.filter(r => ['done', 'failed'].includes(r.state)).length} / {outcomes.length}</span></div>
      <ul>{outcomes.map((r, i) => <li key={r.name + i}><strong>{r.name}</strong><span>{r.state === 'running' ? 'Загрузка и проверка' : r.state === 'queued' ? 'В очереди' : r.error || ('Принято ' + r.accepted)}</span>
        {r.duplicates > 0 && <small>Дубли · {r.duplicates}</small>}{r.rejected > 0 && <small>Не поддерживаются, некорректны или отклонены Mihomo · {r.rejected}</small>}{r.filtered > 0 && <small>Отсеяны при проверке публичного адреса · {r.filtered}</small>}
      </li>)}</ul>
    </section>}
  </>
}

export function PublicCatalog({ items, busy, act }: { items: Catalog[]; busy: boolean; act: Action }) {
  const [expanded, setExpanded] = useState(false)
  return <section className="panel catalog">
    <div className="heading"><h2>Публичные источники</h2><div className="actions">
      <button className="primary" disabled={busy || !items.some(item => item.enabled)} onClick={() => void act('discovery/run', json('POST'), 'Поиск публичных узлов начался')}>Найти публичные узлы</button>
      <button aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>Каталог</button>
    </div></div>
    {expanded && <>
      <ul>{items.map(item => <li key={item.name}>
        <label className="auth-option"><input type="checkbox" checked={item.enabled} onChange={e => void act('catalog', json('PUT', {...item, enabled: e.target.checked}), 'Каталог обновлён')} /> {item.name}</label>
        <small className="catalog-url">{item.url}</small>
      </li>)}</ul>
      <form className="form" onSubmit={e => {
        e.preventDefault()
        const form = e.currentTarget
        const fields = new FormData(form)
        void act('catalog', json('PUT', {name: fields.get('name'), url: fields.get('url'), enabled: true}), 'Источник добавлен в каталог', () => form.reset())
      }}>
        <label>Имя<input name="name" required maxLength={64} /></label>
        <label>Опубликованный HTTPS-адрес<input name="url" type="url" required autoComplete="off" /></label>
        <button disabled={busy}>Добавить источник</button>
      </form>
    </>}
  </section>
}
