import { Alert, Button, Group, NativeSelect, PasswordInput, Stack, Text, Textarea, TextInput } from '@mantine/core';
import { useRef, useState } from 'react';
import type { Task } from './types';

type Probe = {
  Error: string; Command: string; Home: string; Version: string; Profiles: number;
  External: boolean; Plugins: boolean; NoCredentials: boolean;
};

export function HermesFields({ saved }: { saved: Task['Hermes'] }) {
  const [host, setHost] = useState(saved?.Host ?? '');
  const [port, setPort] = useState(String(saved?.Port || 22));
  const [user, setUser] = useState(saved?.User ?? '');
  const [auth, setAuth] = useState(saved?.Auth ?? 'password');
  const [probe, setProbe] = useState<Probe>();
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const request = useRef<AbortController | null>(null);
  const reuse = saved?.HasSecret && saved.Host === host && String(saved.Port) === port &&
    saved.User === user && saved.Auth === auth;
  const placeholder = reuse ? '已保存，留空沿用' : undefined;

  function clearResult() {
    request.current?.abort();
    setBusy(false);
    setProbe(undefined);
    setError('');
  }

  async function check(form: HTMLFormElement) {
    clearResult();
    const controller = new AbortController();
    request.current = controller;
    const body = new URLSearchParams({ action: 'test_hermes', type: 'hermes' });
    for (const [key, value] of new FormData(form)) {
      if (key === 'id' || key === 'copy_from' || key.startsWith('hermes_') || key.startsWith('ssh_')) {
        body.set(key, String(value));
      }
    }
    setBusy(true);
    try {
      // The hidden input named "action" shadows form.action in browsers.
      const endpoint = form.getAttribute('action') || '/admin/backups';
      const response = await fetch(endpoint, { method: 'POST', body, signal: controller.signal });
      if (controller.signal.aborted) return;
      if (response.status === 401 || (response.redirected && new URL(response.url).pathname === '/login')) {
        setError('管理登录已过期，请重新登录后再试。');
        return;
      }
      const data: Probe | null = await response.json().catch(() => null);
      if (controller.signal.aborted) return;
      if (response.ok && data?.Command) setProbe(data);
      else setError(data?.Error || `备份接口返回异常（HTTP ${response.status}），请检查服务和反向代理配置。`);
    } catch {
      if (!controller.signal.aborted) setError('无法连接备份服务，请检查网络或稍后重试。');
    } finally {
      if (!controller.signal.aborted) setBusy(false);
    }
  }

  return <div className="field-grid hermes-fields" onChange={clearResult}>
    <Text size="sm" className="full-row">通过 SSH 备份配置、凭证、插件和定时任务。排除 Skills、对话、记忆和运行日志。请使用私有存储桶。</Text>
    <TextInput name="ssh_host" label="SSH 主机" placeholder="IP 地址或域名" value={host} required
      onChange={e => setHost(e.currentTarget.value)} />
    <TextInput name="ssh_port" label="SSH 端口" type="number" min={1} max={65535} value={port} required
      onChange={e => setPort(e.currentTarget.value)} />
    <TextInput name="ssh_user" label="SSH 用户名" placeholder="运行 Hermes 的 Linux 用户" autoComplete="off"
      value={user} onChange={e => setUser(e.currentTarget.value)} required />
    <NativeSelect name="ssh_auth" label="认证方式" value={auth}
      onChange={e => setAuth(e.currentTarget.value as 'password' | 'key')}
      data={[{ value: 'password', label: '密码' }, { value: 'key', label: 'SSH 私钥' }]} />
    <div className="full-row">
      {auth === 'key'
        ? <Textarea name="ssh_secret" label="SSH 私钥" description="使用无需口令的专用私钥，包含首尾标记。"
            rows={4} autoComplete="off" spellCheck={false} required={!reuse} placeholder={placeholder} />
        : <PasswordInput name="ssh_secret" label="SSH 密码" placeholder={placeholder} autoComplete="new-password"
            required={!reuse} visibilityToggleButtonProps={{ 'aria-label': '切换 SSH 密码可见性' }} />}
    </div>
    <TextInput name="hermes_home" label="Hermes 数据目录" placeholder="自动检测，或填写绝对路径" defaultValue={saved?.Home} />
    <TextInput name="hermes_command" label="Hermes 命令路径" placeholder="自动检测，或填写 /opt/bin/hermes" defaultValue={saved?.Command} />
    <Stack gap="sm" className="full-row" aria-live="polite">
      <Group>
        <Button type="button" variant="light" loading={busy} onClick={e => check(e.currentTarget.form!)}>
          测试连接
        </Button>
        <Text size="xs" c="dimmed">连接测试会在远端试打包并校验，不上传到对象存储。</Text>
      </Group>
      {error && <Alert color="red" title="测试失败">{error}</Alert>}
      {probe?.Command && <Alert color="teal" title="SSH 连接和备份校验通过">
        <div>Hermes{probe.Version ? ` ${probe.Version}` : '（未获取版本号）'} · {probe.Command}</div>
        <div>数据目录 {probe.Home} · 附加 Profile {probe.Profiles} 个</div>
        {probe.NoCredentials && <div>未发现 .env 或 auth.json，请检查外部凭证。</div>}
        {(probe.External || probe.Plugins) && <div>新机需要具备对应的插件依赖、路径及外部服务。</div>}
      </Alert>}
    </Stack>
  </div>;
}
