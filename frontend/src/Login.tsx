import { Alert, Button, Paper, PasswordInput, Stack, Text, Title } from '@mantine/core';
import { useState } from 'react';
import { ArrowRight, CircleAlert, LockKeyhole } from 'lucide-react';
import { Icon } from './Icon';
import { mount, ThemeButton } from './shared';

type LoginView = { Title: string; Error: string; Next: string; NeedAdmin: boolean };

function Login({ view }: { view: LoginView }) {
  const [submitting, setSubmitting] = useState(false);
  return <main className="login-workspace">
    <div className="login-theme"><ThemeButton /></div>
    <Paper withBorder className="login-panel" shadow="sm">
      <form method="post" action="/login" onSubmit={() => setSubmitting(true)}>
        <Stack gap="md">
          <div><span className="icon-tile login-lock"><Icon glyph={LockKeyhole} size={22} /></span>
            <Title order={1} size="h2">{view.Title}</Title>
            <Text c="dimmed" size="sm" mt={6}>{view.NeedAdmin ? '请输入管理密码' : '请输入访问密码'}</Text></div>
          {view.Error && <Alert color="red" icon={<Icon glyph={CircleAlert} />} role="alert">{view.Error}</Alert>}
          <input type="hidden" name="next" value={view.Next} />
          <PasswordInput name="password" label="密码" autoComplete="current-password" autoFocus required
            visibilityToggleButtonProps={{ 'aria-label': '切换密码可见性' }} />
          <Button type="submit" loading={submitting} rightSection={<Icon glyph={ArrowRight} />}>进入</Button>
        </Stack>
      </form>
    </Paper>
  </main>;
}

mount<LoginView>('login-app', view => <Login view={view} />);
