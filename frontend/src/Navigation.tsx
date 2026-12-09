import * as Tabs from '@radix-ui/react-tabs';
import { useEffect, useRef, useState } from 'react';
import { createRoot } from 'react-dom/client';
import { LogOut, Moon, Search, Settings, Sun } from 'lucide-react';
import { Icon } from './Icon';
import { adoptLegacyTheme, readPreference, savePreference, themeKey } from './appearance';
import type { LinkGroup, NavLink } from './shared';

type HomeLink = NavLink & { Host: string; Initial: string };
type HomeGroup = LinkGroup & { Links: HomeLink[] | null };
type HomeView = { Title: string; Groups: HomeGroup[] | null; IsAdmin: boolean };
type LinkItem = { link: HomeLink; group: HomeGroup };

const groupKey = 'navs:group';

function LinkGrid({ items, searching, firstResult }: {
  items: LinkItem[];
  searching: boolean;
  firstResult: React.RefObject<HTMLAnchorElement | null>;
}) {
  if (items.length === 0) {
    return <p className="portal-empty" role="status">{searching ? '没有匹配的链接' : '这个分组还没有链接'}</p>;
  }
  return <div className="portal-grid">
    {items.map(({ link, group }, i) => (
      <a key={link.id} className="portal-card" ref={i === 0 ? firstResult : undefined}
        data-first={searching && i === 0 ? '' : undefined} href={link.url}
        target={link.sameTab ? undefined : '_blank'} rel="noopener noreferrer" title={link.url}>
        {searching && <span className="portal-card-group">{group.name}</span>}
        <span className="portal-card-icon" aria-hidden="true">
          {link.icon ? <img src={'/icons/' + encodeURIComponent(link.icon)} alt="" loading="lazy" />
            : <span className="portal-letter">{link.Initial}</span>}
        </span>
        <span className="portal-card-name">{link.name}</span>
        <span className={link.desc ? 'portal-card-sub' : 'portal-card-sub portal-host'}>{link.desc || link.Host}</span>
      </a>
    ))}
  </div>;
}

function Navigation({ view }: { view: HomeView }) {
  const groups = view.Groups || [];
  const [groupId, setGroupId] = useState(() => {
    const saved = readPreference(groupKey);
    return groups.find(group => group.id === saved)?.id || groups[0]?.id || '';
  });
  const [theme, setTheme] = useState(() => {
    const saved = readPreference(themeKey);
    return saved === 'light' || saved === 'dark' ? saved : 'auto';
  });
  const [systemDark, setSystemDark] = useState(() => matchMedia('(prefers-color-scheme: dark)').matches);
  const dark = theme === 'auto' ? systemDark : theme === 'dark';
  const [query, setQuery] = useState('');
  const search = useRef<HTMLInputElement>(null);
  const firstResult = useRef<HTMLAnchorElement>(null);
  const words = query.toLowerCase().trim().split(/\s+/).filter(Boolean);
  const searching = words.length > 0;
  const matches = searching ? groups.flatMap(group => (group.Links || [])
    .filter(link => words.every(word => [link.name, link.url, link.desc || ''].join(' ').toLowerCase().includes(word)))
    .map(link => ({ link, group }))) : [];

  useEffect(() => {
    const system = matchMedia('(prefers-color-scheme: dark)');
    const onThemeChange = (event: MediaQueryListEvent) => setSystemDark(event.matches);
    system.addEventListener('change', onThemeChange);
    const focusSearch = (event: KeyboardEvent) => {
      if (event.key === '/' && !event.ctrlKey && !event.metaKey && !event.altKey && !event.isComposing &&
          !event.defaultPrevented && !document.activeElement?.matches('input, textarea, select, [contenteditable]')) {
        event.preventDefault();
        search.current?.focus();
      }
    };
    document.addEventListener('keydown', focusSearch);
    return () => {
      document.removeEventListener('keydown', focusSearch);
      system.removeEventListener('change', onThemeChange);
    };
  }, []);

  return <main className="portal" data-theme={dark ? 'dark' : 'light'}>
    <h1 className="portal-sr-only">{view.Title}</h1>
    <div className="portal-search">
      <Icon glyph={Search} />
      <input ref={search} type="search" aria-label="搜索链接" placeholder="搜索名称、地址或备注"
        autoComplete="off" spellCheck={false} value={query} onChange={event => setQuery(event.currentTarget.value)}
        onKeyDown={event => {
          if (event.nativeEvent.isComposing) return;
          if (event.key === 'Enter' && firstResult.current) {
            event.preventDefault();
            firstResult.current.click();
          } else if (event.key === 'Escape') {
            if (query) setQuery('');
            else search.current?.blur();
          }
        }} />
      <kbd>/</kbd>
    </div>
    {groups.length > 0 && <Tabs.Root value={searching ? '' : groupId} activationMode="manual" onValueChange={id => {
      setGroupId(id);
      setQuery('');
      savePreference(groupKey, id);
    }}>
      <Tabs.List className="portal-tabs" aria-label="链接分组" data-searching={searching ? '' : undefined}>
        {groups.map(group => <Tabs.Trigger value={group.id} key={group.id} className="portal-tab">
          {group.name}<span>{group.Links?.length || 0}</span>
        </Tabs.Trigger>)}
      </Tabs.List>
      {!searching && groups.map(group => <Tabs.Content value={group.id} key={group.id}>
        {groupId === group.id && <LinkGrid items={(group.Links || []).map(link => ({ link, group }))}
          firstResult={firstResult} searching={false} />}
      </Tabs.Content>)}
    </Tabs.Root>}
    {searching && <LinkGrid items={matches} searching firstResult={firstResult} />}
    {!searching && !groups.length && <p className="portal-empty">还没有链接。{view.IsAdmin && <a href="/admin">去后台添加</a>}</p>}
    <footer className="portal-footer">
      <a href="/admin"><Icon glyph={Settings} size={14} />管理</a>
      <button type="button" onClick={() => {
        const next = dark ? 'light' : 'dark';
        setTheme(next);
        savePreference(themeKey, next);
      }}><Icon glyph={dark ? Sun : Moon} size={14} />{dark ? '浅色' : '深色'}</button>
      <form method="post" action="/logout"><button type="submit"><Icon glyph={LogOut} size={14} />退出</button></form>
    </footer>
  </main>;
}

const root = document.getElementById('navigation-app');
if (root?.dataset.view) {
  adoptLegacyTheme();
  const view: HomeView = JSON.parse(root.dataset.view);
  createRoot(root).render(<Navigation view={view} />);
}
