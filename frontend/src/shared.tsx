import '@mantine/core/styles.css';
import './backup.css';
import './shared.css';
import { Anchor, Button, Group, MantineProvider, Text, localStorageColorSchemeManager, useComputedColorScheme, useMantineColorScheme } from '@mantine/core';
import type { ReactNode } from 'react';
import { createRoot } from 'react-dom/client';
import { House, LogOut, Moon, Sun } from 'lucide-react';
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

export function Header({ title, parent, actions }: { title: string; parent?: string; actions?: ReactNode }) {
  return <header className="app-bar"><div className="app-bar-inner">
    <Group gap="sm">
      {parent && <><Anchor href="/" c="dimmed" size="sm" className="icon-label"><Icon glyph={House} />{parent}</Anchor><Text c="dimmed" size="xs">/</Text></>}
      <Text fw={650}>{title}</Text>
    </Group>
    <Group gap="xs">{actions}<ThemeButton /></Group>
  </div></header>;
}

export function Logout() {
  return <form action="/logout" method="post"><Button type="submit" size="compact-sm" variant="subtle" color="gray"
    leftSection={<Icon glyph={LogOut} />}>退出</Button></form>;
}

export function LinkIcon({ link }: { link: Pick<NavLink, 'name' | 'icon'> }) {
  return <span className="link-icon" aria-hidden="true">{link.icon
    ? <img src={'/icons/' + encodeURIComponent(link.icon)} alt="" loading="lazy" />
    : Array.from(link.name.trim())[0]?.toUpperCase() || '?'}</span>;
}
