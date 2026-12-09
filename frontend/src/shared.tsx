import '@mantine/core/styles.css';
import './backup.css';
import './shared.css';
import { Button, Group, MantineProvider, localStorageColorSchemeManager, useComputedColorScheme, useMantineColorScheme } from '@mantine/core';
import type { ReactNode } from 'react';
import { createRoot } from 'react-dom/client';
import { Archive, House, Link, LogOut, Moon, Sun } from 'lucide-react';
import { adoptLegacyTheme, themeKey } from './appearance';
import { Icon } from './Icon';

export type LinkGroup = { id: string; name: string };
export type NavLink = { id: string; groupId: string; name: string; url: string; icon?: string; desc?: string; sameTab?: boolean };
export type NavData = { version: number; groups: LinkGroup[]; links: NavLink[] };

export function mount<T>(id: string, page: (view: T) => ReactNode) {
  const root = document.getElementById(id);
  if (root?.dataset.view) {
    adoptLegacyTheme();
    const colorSchemeManager = localStorageColorSchemeManager({ key: themeKey });
    createRoot(root).render(<MantineProvider defaultColorScheme="auto" colorSchemeManager={colorSchemeManager}
      withCssVariables={false} withGlobalClasses={false}>
      {page(JSON.parse(root.dataset.view) as T)}
    </MantineProvider>);
  }
}

export function ThemeButton() {
  const { toggleColorScheme } = useMantineColorScheme();
  const scheme = useComputedColorScheme('light', { getInitialValueInEffect: true });
  return <Button variant="default" size="compact-sm" onClick={toggleColorScheme}
    leftSection={<Icon glyph={scheme === 'dark' ? Sun : Moon} />}>{scheme === 'dark' ? '浅色' : '深色'}</Button>;
}

const adminLinks = [
  { href: '/navigation', label: '导航', icon: House },
  { href: '/admin', label: '导航管理', icon: Link },
  { href: '/admin/backups', label: '备份管理', icon: Archive },
] as const;

export function AdminHeader({ current }: { current: '/admin' | '/admin/backups' }) {
  return <header className="app-bar"><div className="app-bar-inner">
    <Group component="nav" aria-label="管理菜单" gap="xs" wrap="nowrap">
      {adminLinks.map(({ href, label, icon }) => <Button key={href} component="a" href={href} size="compact-sm"
        variant={href === current ? 'light' : 'subtle'} aria-current={href === current ? 'page' : undefined}
        leftSection={<Icon glyph={icon} />}>{label}</Button>)}
    </Group>
    <Group gap="xs" wrap="nowrap"><Logout /><ThemeButton /></Group>
  </div></header>;
}

function Logout() {
  return <form action="/logout" method="post"><Button type="submit" size="compact-sm" variant="subtle" color="gray"
    leftSection={<Icon glyph={LogOut} />}>退出</Button></form>;
}

export function LinkIcon({ link }: { link: Pick<NavLink, 'name' | 'icon'> }) {
  return <span className="link-icon" aria-hidden="true">{link.icon
    ? <img src={'/icons/' + encodeURIComponent(link.icon)} alt="" loading="lazy" />
    : Array.from(link.name.trim())[0]?.toUpperCase() || '?'}</span>;
}
