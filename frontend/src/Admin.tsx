import { ActionIcon, Alert, Anchor, Button, Checkbox, FileButton, Group, Modal, NativeSelect, Paper, Stack, Text, TextInput, Title } from '@mantine/core';
import { useEffect, useRef, useState } from 'react';
import type { DragEvent, FormEvent } from 'react';
import { Archive, ArrowDown, ArrowUp, Download, Folder, Globe, ImageUp, Link, Pencil, Plus, Search, Trash2, Upload } from 'lucide-react';
import { Icon } from './Icon';
import { Header, LinkIcon, Logout, mount } from './shared';
import type { LinkGroup, NavData, NavLink } from './shared';

class APIError extends Error {
  constructor(readonly status: number, message: string) { super(message); }
}

async function api<T>(url: string, method = 'GET', body?: object | Blob): Promise<T> {
  const response = await fetch(url, {
    method,
    headers: body && !(body instanceof Blob) ? { 'Content-Type': 'application/json' } : undefined,
    body: body instanceof Blob ? body : body && JSON.stringify(body),
  });
  if (response.status === 401 || response.status === 403) {
    window.location.assign('/login?next=/admin');
    throw new APIError(response.status, '请重新登录');
  }
  const data = await response.json().catch(() => null);
  if (!response.ok) throw new APIError(response.status, data?.error || '请求失败（' + response.status + '）');
  return data as T;
}

const errorMessage = (reason: unknown) => reason instanceof Error ? reason.message : '操作失败';
const newID = () => Array.from(crypto.getRandomValues(new Uint8Array(12)), n => n.toString(16).padStart(2, '0')).join('');
const blankLink = (groupId: string): NavLink => ({ id: '', groupId, name: '', url: '' });
const CDN = 'https://cdn.jsdelivr.net/gh/homarr-labs/dashboard-icons';
const uploadIcon = async (file: Blob) => {
  if (file.size > 512 * 1024) throw new Error('图片不能超过 512KB');
  return (await api<{icon: string}>('/api/icons/upload', 'POST', file)).icon;
};

async function findIcon(text: string) {
  if (!text) throw new Error('请输入图标名称或图片地址');
  const name = text.toLowerCase().replace(/\.(svg|png|webp)$/, '').replace(/\s+/g, '-');
  const urls = /^https?:\/\//i.test(text) ? [text] : [CDN + '/svg/' + name + '.svg', CDN + '/png/' + name + '.png'];
  const unreachable: string[] = [];
  let lastError: unknown;
  for (const url of urls) {
    try { return (await api<{icon: string}>('/api/icons/fetch', 'POST', { url })).icon; }
    catch (reason) {
      lastError = reason;
      if (reason instanceof APIError && reason.status === 502) unreachable.push(url);
    }
  }
  for (const url of unreachable) {
    try {
      const response = await fetch(url, { credentials: 'omit', signal: AbortSignal.timeout(8000) });
      if (response.ok) return await uploadIcon(await response.blob());
    } catch { /* Try the next available format. */ }
  }
  if (urls.length > 1 && !unreachable.length) throw new Error('图标库里没有找到这个名称');
  throw lastError || new Error('获取图标失败');
}

function LinkEditor({ link, groups, busy, saveError, onSave, onClose }: {
  link: NavLink; groups: LinkGroup[]; busy: boolean; saveError?: string; onSave: (link: NavLink) => void; onClose: () => void;
}) {
  const [draft, setDraft] = useState(link);
  const [source, setSource] = useState('');
  const [iconBusy, setIconBusy] = useState(false);
  const [error, setError] = useState('');
  const set = <K extends keyof NavLink>(key: K, value: NavLink[K]) => setDraft(current => ({ ...current, [key]: value }));
  async function iconAction(load: () => Promise<string>) {
    if (iconBusy) return;
    setIconBusy(true);
    setError('');
    try { set('icon', await load()); }
    catch (reason) { setError(errorMessage(reason)); }
    finally { setIconBusy(false); }
  }
  function save(event: FormEvent) {
    event.preventDefault();
    if (!iconBusy && !busy) onSave(draft);
  }
  return <form onSubmit={save} onPaste={event => {
    const image = Array.from(event.clipboardData.files).find(file => file.type.startsWith('image/'));
    if (image) { event.preventDefault(); void iconAction(() => uploadIcon(image)); }
  }}>
    <Stack gap="sm">
      {(error || saveError) && <Alert color="red" role="alert">{error || saveError}</Alert>}
      <TextInput label="名称" value={draft.name} onChange={event => set('name', event.currentTarget.value)} maxLength={64} required autoFocus />
      <TextInput label="地址" type="url" value={draft.url} onChange={event => set('url', event.currentTarget.value)} placeholder="https://" required />
      <div className="field-grid">
        <NativeSelect label="分组" value={draft.groupId} onChange={event => set('groupId', event.currentTarget.value)}
          data={groups.map(group => ({ value: group.id, label: group.name }))} />
        <TextInput label="备注（可选）" value={draft.desc || ''} onChange={event => set('desc', event.currentTarget.value)} maxLength={200} />
      </div>
      <div className="admin-icon-tools">
        <LinkIcon link={draft} />
        <TextInput label="图标" value={source} onChange={event => setSource(event.currentTarget.value)}
          placeholder="图标名称或图片地址" onKeyDown={event => {
            if (event.key === 'Enter') { event.preventDefault(); void iconAction(() => findIcon(source.trim() || draft.name.trim())); }
          }} />
      </div>
      <Group gap="xs">
        <Button type="button" size="compact-sm" variant="default" leftSection={<Icon glyph={Search} />} disabled={iconBusy} onClick={() => iconAction(() => findIcon(source.trim() || draft.name.trim()))}>获取图标</Button>
        <Button type="button" size="compact-sm" variant="default" leftSection={<Icon glyph={Globe} />} disabled={iconBusy} onClick={() => iconAction(async () => {
          const url = draft.url.trim();
          if (!/^https?:\/\//i.test(url)) throw new Error('请先填写以 http:// 或 https:// 开头的网站地址');
          return (await api<{icon: string}>('/api/icons/site', 'POST', { url })).icon;
        })}>从网站获取</Button>
        <FileButton accept="image/*,.ico,.svg" onChange={file => { if (file) void iconAction(() => uploadIcon(file)); }}>
          {props => <Button {...props} type="button" size="compact-sm" variant="default" leftSection={<Icon glyph={ImageUp} />} disabled={iconBusy}>上传图片</Button>}
        </FileButton>
        {draft.icon && <Button type="button" size="compact-sm" variant="subtle" color="gray" disabled={iconBusy} onClick={() => set('icon', '')}>移除图标</Button>}
      </Group>
      <Text size="xs" c="dimmed">支持粘贴图片或按名称查找 <Anchor href="https://github.com/homarr-labs/dashboard-icons" target="_blank" rel="noreferrer">dashboard-icons</Anchor>。</Text>
      <Checkbox label="在当前标签页打开" checked={!!draft.sameTab} onChange={event => set('sameTab', event.currentTarget.checked)} />
      <Group justify="flex-end" mt="sm"><Button type="button" variant="default" onClick={onClose}>取消</Button>
        <Button type="submit" loading={busy} disabled={iconBusy}>保存链接</Button></Group>
    </Stack>
  </form>;
}

type DragItem = { kind: 'group' | 'link'; id: string };

function Admin({ title }: { title: string }) {
  const [data, setData] = useState<NavData | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const writeLock = useRef(false);
  const [message, setMessage] = useState<{ text: string; error?: boolean }>();
  const [groupID, setGroupID] = useState('');
  const [groupEditor, setGroupEditor] = useState<LinkGroup>();
  const [linkEditor, setLinkEditor] = useState<NavLink>();
  const [confirmation, setConfirmation] = useState<{ text: string; run: () => Promise<void> }>();
  const drag = useRef<DragItem | null>(null);
  const [dropTarget, setDropTarget] = useState('');

  async function load() {
    setLoading(true);
    try { setData(await api<NavData>('/api/data')); }
    catch (reason) { setMessage({ text: errorMessage(reason), error: true }); }
    finally { setLoading(false); }
  }
  useEffect(() => { void load(); }, []);
  const active = data?.groups.find(group => group.id === groupID) || data?.groups[0];
  const links = data?.links.filter(link => link.groupId === active?.id) || [];

  async function write(operation: () => Promise<NavData>, text: string) {
    if (writeLock.current) return false;
    writeLock.current = true;
    setBusy(true);
    setMessage(undefined);
    try {
      setData(await operation());
      setMessage({ text });
      return true;
    } catch (reason) {
      const text = errorMessage(reason);
      if (reason instanceof APIError && reason.status === 409) await load();
      setMessage({ text, error: true });
      return false;
    } finally { writeLock.current = false; setBusy(false); }
  }

  const commit = (change: (draft: NavData) => void, text = '已保存') => {
    if (!data) return Promise.resolve(false);
    const draft = structuredClone(data);
    change(draft);
    return write(() => api<NavData>('/api/data', 'PUT', draft), text);
  };

  function reorder(kind: DragItem['kind'], from: string, to: string) {
    if (from === to) return;
    void commit(draft => {
      const source = kind === 'group' ? draft.groups : draft.links;
      const fromIndex = source.findIndex(item => item.id === from);
      const toIndex = source.findIndex(item => item.id === to);
      if (fromIndex < 0 || toIndex < 0) return;
      if (kind === 'group') draft.groups.splice(toIndex, 0, ...draft.groups.splice(fromIndex, 1));
      else draft.links.splice(toIndex, 0, ...draft.links.splice(fromIndex, 1));
    }, '顺序已保存');
  }

  function dragProps(kind: DragItem['kind'], id: string) {
    const key = kind + id;
    return {
      draggable: !busy,
      'data-drop-target': dropTarget === key,
      onDragStart: (event: DragEvent) => {
        drag.current = { kind, id };
        event.dataTransfer.setData('text/plain', id);
      },
      onDragEnd: () => { drag.current = null; setDropTarget(''); },
      onDragOver: (event: DragEvent) => {
        if (!busy && drag.current && (kind === 'group' || drag.current.kind === kind)) {
          event.preventDefault();
          setDropTarget(key);
        }
      },
      onDrop: (event: DragEvent) => {
        event.preventDefault();
        const item = drag.current;
        drag.current = null;
        setDropTarget('');
        if (!item || busy) return;
        if (item.kind === kind) reorder(kind, item.id, id);
        else if (kind === 'group') void commit(draft => {
          const link = draft.links.find(link => link.id === item.id);
          if (link) link.groupId = id;
        }, '链接已移动');
      },
    };
  }

  function askDelete(kind: DragItem['kind'], item: LinkGroup | NavLink) {
    setConfirmation({
      text: '确定删除「' + item.name + '」？' + (kind === 'group' ? '此分组下的链接也会删除。' : ''),
      run: async () => {
        if (await commit(draft => {
          if (kind === 'group') {
            draft.groups = draft.groups.filter(group => group.id !== item.id);
            draft.links = draft.links.filter(link => link.groupId !== item.id);
          } else draft.links = draft.links.filter(link => link.id !== item.id);
        }, '已删除')) setConfirmation(undefined);
      },
    });
  }

  function controls(kind: DragItem['kind'], item: LinkGroup | NavLink, ids: string[], i: number) {
    return <Group gap={4} wrap="nowrap">
      <ActionIcon size="sm" variant="subtle" color="gray" title="上移" aria-label={'上移 ' + item.name} disabled={busy || i === 0}
        onClick={() => reorder(kind, item.id, ids[i - 1])}><Icon glyph={ArrowUp} /></ActionIcon>
      <ActionIcon size="sm" variant="subtle" color="gray" title="下移" aria-label={'下移 ' + item.name} disabled={busy || i === ids.length - 1}
        onClick={() => reorder(kind, item.id, ids[i + 1])}><Icon glyph={ArrowDown} /></ActionIcon>
      <ActionIcon size="sm" variant="subtle" title="编辑" aria-label={'编辑 ' + item.name} disabled={busy}
        onClick={() => kind === 'group' ? setGroupEditor(item) : setLinkEditor(item as NavLink)}><Icon glyph={Pencil} /></ActionIcon>
      <ActionIcon size="sm" variant="subtle" color="red" title="删除" aria-label={'删除 ' + item.name}
        disabled={busy} onClick={() => askDelete(kind, item)}><Icon glyph={Trash2} /></ActionIcon>
    </Group>;
  }

  return <>
    <Header title="链接管理" parent={title} actions={<>
      <Button component="a" href="/admin/backups" size="compact-sm" variant="light" leftSection={<Icon glyph={Archive} />}>备份管理</Button>
      <Button component="a" href="/api/export" size="compact-sm" variant="default" leftSection={<Icon glyph={Download} />}>导出</Button>
      <FileButton accept=".json,application/json" onChange={file => {
        if (file) setConfirmation({ text: '导入「' + file.name + '」会替换现有的分组和链接。', run: async () => {
          if (await write(() => api<NavData>('/api/import', 'POST', file), '已导入')) setConfirmation(undefined);
        } });
      }}>{props => <Button {...props} size="compact-sm" variant="default" leftSection={<Icon glyph={Upload} />} disabled={busy}>导入</Button>}</FileButton>
      <Logout />
    </>} />
    <main className="workspace">
      <div className="page-heading"><Title order={1}>链接管理</Title></div>
      {message && <Alert className="page-notice" color={message.error ? 'red' : 'teal'} role={message.error ? 'alert' : 'status'}
        withCloseButton closeButtonLabel="关闭消息" onClose={() => setMessage(undefined)}>{message.text}</Alert>}
      {loading ? <Text c="dimmed">正在加载导航数据…</Text> : !data ? <Button variant="default" onClick={load}>重新加载</Button> :
        <div className="admin-columns">
          <Paper withBorder className="admin-panel">
            <Group justify="space-between" mb="sm"><Title order={2} size="h4" className="icon-label"><Icon glyph={Folder} />分组</Title>
              <Button size="compact-sm" variant="light" leftSection={<Icon glyph={Plus} />} onClick={() => setGroupEditor({ id: '', name: '' })} disabled={busy}>新建分组</Button></Group>
            {data.groups.map((group, i) => <div className="admin-item" {...dragProps('group', group.id)} data-selected={active?.id === group.id} key={group.id}>
              <Button variant="subtle" size="compact-sm" className="admin-label" onClick={() => setGroupID(group.id)}>{group.name}</Button>
              {controls('group', group, data.groups.map(group => group.id), i)}
            </div>)}
            {data.groups.length === 0 && <Text c="dimmed" size="sm">暂无分组。</Text>}
          </Paper>
          <Paper withBorder className="admin-panel">
            <Group justify="space-between" mb="sm"><Title order={2} size="h4" className="icon-label"><Icon glyph={Link} />{active ? active.name + ' · 链接' : '链接'}</Title>
              <Button size="compact-sm" leftSection={<Icon glyph={Plus} />} disabled={busy || !active} onClick={() => setLinkEditor(blankLink(active?.id || ''))}>添加链接</Button></Group>
            {links.map((link, i) => <div className="admin-item" {...dragProps('link', link.id)} key={link.id}>
              <Group gap="sm" wrap="nowrap" className="admin-label"><LinkIcon link={link} />
                <div className="admin-label"><Anchor href={link.url} target="_blank" rel="noreferrer" fw={600}>{link.name}</Anchor>
                  <Text size="xs" c="dimmed">{link.desc || link.url}</Text></div></Group>
              {controls('link', link, links.map(link => link.id), i)}
            </div>)}
            {links.length ? <Text size="xs" c="dimmed" mt="sm">可拖动排序。将链接拖到分组上可移动链接。</Text>
              : <Text c="dimmed" size="sm">{active ? '这个分组还没有链接。' : '请先新建分组。'}</Text>}
          </Paper>
        </div>}
    </main>

    <Modal opened={!!groupEditor} onClose={() => !busy && setGroupEditor(undefined)} title={groupEditor?.id ? '编辑分组' : '新建分组'}
      closeButtonProps={{ 'aria-label': '关闭分组编辑' }}>
      {groupEditor && <form onSubmit={async event => {
        event.preventDefault();
        const group = { ...groupEditor, id: groupEditor.id || newID() };
        if (await commit(draft => {
          if (groupEditor.id) draft.groups = draft.groups.map(current => current.id === group.id ? group : current);
          else draft.groups.push(group);
        })) { setGroupID(group.id); setGroupEditor(undefined); }
      }}>
        <Stack>{message?.error && <Alert color="red" role="alert">{message.text}</Alert>}
          <TextInput label="分组名称" value={groupEditor.name} maxLength={32} required autoFocus
          onChange={event => setGroupEditor({ ...groupEditor, name: event.currentTarget.value })} />
          <Group justify="flex-end"><Button type="button" variant="default" onClick={() => setGroupEditor(undefined)}>取消</Button>
            <Button type="submit" loading={busy}>保存分组</Button></Group></Stack>
      </form>}
    </Modal>
    <Modal opened={!!linkEditor} onClose={() => !busy && setLinkEditor(undefined)} title={linkEditor?.id ? '编辑链接' : '添加链接'}
      size="lg" closeButtonProps={{ 'aria-label': '关闭链接编辑' }}>
      {linkEditor && data && <LinkEditor key={linkEditor.id || 'new'} link={linkEditor} groups={data.groups} busy={busy}
        saveError={message?.error ? message.text : undefined}
        onClose={() => setLinkEditor(undefined)} onSave={async value => {
          const link = { ...value, id: value.id || newID() };
          if (await commit(draft => {
            if (value.id) draft.links = draft.links.map(current => current.id === link.id ? link : current);
            else draft.links.push(link);
          })) { setGroupID(link.groupId); setLinkEditor(undefined); }
        }} />}
    </Modal>
    <Modal opened={!!confirmation} onClose={() => !busy && setConfirmation(undefined)} title="确认操作" closeButtonProps={{ 'aria-label': '关闭确认' }}>
      <Stack>{message?.error && <Alert color="red" role="alert">{message.text}</Alert>}
        <Text>{confirmation?.text}</Text><Group justify="flex-end">
        <Button variant="default" onClick={() => setConfirmation(undefined)}>取消</Button>
        <Button color="red" data-danger loading={busy} onClick={() => confirmation?.run()}>确认</Button>
      </Group></Stack>
    </Modal>
  </>;
}

mount<{Title: string}>('admin-app', view => <Admin title={view.Title} />);
