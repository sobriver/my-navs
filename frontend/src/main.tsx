import { useEffect, useState } from 'react';
import {
  Accordion, ActionIcon, Alert, Anchor, Badge, Button, Drawer, Group, Menu, Modal, Paper, Stack, Table, Text, Title,
} from '@mantine/core';
import {
  Archive, CircleAlert, CircleCheck, CircleMinus, CircleX, Clock, Copy, Ellipsis,
  History as HistoryIcon, LoaderCircle, Pencil, Play, Plus, Trash2,
} from 'lucide-react';
import { Icon } from './Icon';
import { TaskEditor } from './TaskEditor';
import { AdminHeader, mount } from './shared';
import type { BackupView, Run, TaskRow } from './types';

const base = '/admin/backups';
const providers: Record<string, string> = { aws: 'Amazon S3', oss: '阿里云 OSS', cos: '腾讯云 COS' };
const storageClasses: Record<string, string> = { standard: '标准存储', archive: '归档', deep: '冷归档 / 深度归档' };
const statuses = {
  成功: ['teal', CircleCheck], 失败: ['red', CircleX], 中断: ['orange', CircleAlert],
  跳过: ['gray', CircleMinus], 排队中: ['gray', Clock], 运行中: ['yellow', LoaderCircle],
} as const;
const isActive = (run: Run) => run.Status === '排队中' || run.Status === '运行中';

function formatFileSize(bytes: number) {
  if (!bytes) return '—';
  const units = ['字节', 'KB', 'MB', 'GB', 'TB', 'PB'];
  let size = bytes;
  let unit = 0;
  while (size >= 1024 && unit < units.length - 1) {
    size /= 1024;
    unit++;
  }
  return size.toLocaleString('zh-CN', { maximumFractionDigits: unit ? 2 : 0 }) + ' ' + units[unit];
}

function historyLink(task: number, run?: number) {
  return base + '?history=' + task + (run ? '&run=' + run : '');
}

function Status({ run, link = false }: { run: Run; link?: boolean }) {
  const [color, glyph] = statuses[run.Status as keyof typeof statuses] || ['gray', CircleAlert];
  if (link) {
    return <Anchor href={historyLink(run.TaskID, run.ID)} aria-label={'执行 ' + run.ID + ' · ' + run.Status}
      title={'执行 ' + run.ID + ' · ' + run.Status} c={color}>
      <Icon glyph={glyph} size={18} />
    </Anchor>;
  }
  const label = <Badge variant="light" color={color} leftSection={<Icon glyph={glyph} size={12} />}>{run.Status}</Badge>;
  return label;
}

function TaskList({ tasks }: { tasks: TaskRow[] }) {
  const [runTask, setRunTask] = useState<TaskRow | null>(null);
  const [running, setRunning] = useState(false);
  const [deleting, setDeleting] = useState<TaskRow | null>(null);
  const [submitting, setSubmitting] = useState(false);
  if (!tasks.length) return (
    <Paper withBorder className="empty-state">
      <span className="icon-tile"><Icon glyph={Archive} size={22} /></span>
      <Title order={2} size="h3">还没有备份任务</Title>
      <Text c="dimmed">设置备份来源、存储目标和 Cron 后即可自动备份。</Text>
      <Button component="a" href={base + '?new=1'} leftSection={<Icon glyph={Plus} />}>新建备份任务</Button>
    </Paper>
  );
  return <><Paper withBorder className="table-card">
    <Table className="task-table" verticalSpacing="md" horizontalSpacing="lg" highlightOnHover>
      <Table.Thead><Table.Tr>
        <Table.Th>任务</Table.Th><Table.Th>存储目标</Table.Th><Table.Th>下次执行</Table.Th>
        <Table.Th>最近 3 次</Table.Th><Table.Th>操作</Table.Th>
      </Table.Tr></Table.Thead>
      <Table.Tbody>{tasks.map(task => <Table.Tr key={task.ID}>
        <Table.Td data-label="任务">
          <Anchor fw={650} href={historyLink(task.ID)}>{task.Name}</Anchor>
          <Text size="xs" c="dimmed" className="break-text">
            {task.Hermes ? `Hermes Agent · ${task.Hermes.User}@${task.Hermes.Host}:${task.Hermes.Port}`
              : task.MariaDB ? `MariaDB · ${task.MariaDB.Host}:${task.MariaDB.Port} · ${task.MariaDB.Database || '所有可访问的数据库'}` : task.Source}
          </Text>
        </Table.Td>
        <Table.Td data-label="存储目标">
          <Text size="sm">{providers[task.Provider] || task.Provider}</Text>
          <Text size="xs" c="dimmed" className="break-text">{task.Bucket} · {storageClasses[task.Class] || task.Class} · {task.Keep} 份</Text>
        </Table.Td>
        <Table.Td data-label="下次执行">
          <Text size="sm">{task.Next || '—'}</Text>
          <Text component="code" size="xs" c="dimmed">{task.Cron}</Text>
        </Table.Td>
        <Table.Td data-label="最近 3 次"><Group gap="sm" wrap="nowrap">
          {task.Recent.length ? <Group gap={5} wrap="nowrap">
            {task.Recent.map(run => <Status key={run.ID} run={run} link />)}
          </Group> : <Text size="sm" c="dimmed">暂无执行</Text>}
          <ActionIcon component="a" href={historyLink(task.ID)} variant="default" title="查看全部执行历史"
            aria-label={'查看「' + task.Name + '」的全部执行历史'}><Icon glyph={HistoryIcon} /></ActionIcon>
        </Group></Table.Td>
        <Table.Td data-label="操作"><Group gap={6} wrap="nowrap">
          <Button type="button" size="compact-sm" variant="light" leftSection={<Icon glyph={Play} />}
            onClick={() => setRunTask(task)}>立即执行</Button>
          <Menu withinPortal shadow="md" position="bottom-end">
            <Menu.Target><Button variant="subtle" color="gray" size="compact-sm" leftSection={<Icon glyph={Ellipsis} />} aria-label={task.Name + '的更多操作'}>更多</Button></Menu.Target>
            <Menu.Dropdown>
              <Menu.Item component="a" href={base + '?edit=' + task.ID} leftSection={<Icon glyph={Pencil} />}>编辑任务</Menu.Item>
              <Menu.Item component="a" href={base + '?new=1&copy=' + task.ID} leftSection={<Icon glyph={Copy} />}>复制任务</Menu.Item>
              <Menu.Item color="red" leftSection={<Icon glyph={Trash2} />} onClick={() => setDeleting(task)}>删除任务</Menu.Item>
            </Menu.Dropdown>
          </Menu>
        </Group></Table.Td>
      </Table.Tr>)}</Table.Tbody>
    </Table>
  </Paper>
  <Modal opened={!!runTask} onClose={() => !running && setRunTask(null)} title="确认立即执行"
    closeButtonProps={{ 'aria-label': '关闭执行确认' }}>
    <form method="post" action={base} onSubmit={() => setRunning(true)}>
      <input type="hidden" name="id" value={runTask?.ID} />
      <input type="hidden" name="action" value="run" />
      <Stack>
        <Text>确定立即执行「{runTask?.Name}」的备份吗？</Text>
        <Group justify="flex-end">
          <Button type="button" variant="default" onClick={() => setRunTask(null)} disabled={running} data-autofocus>取消</Button>
          <Button type="submit" loading={running} leftSection={<Icon glyph={Play} />}>确认执行</Button>
        </Group>
      </Stack>
    </form>
  </Modal>
  <Modal opened={!!deleting} onClose={() => !submitting && setDeleting(null)} title="删除备份任务"
    closeButtonProps={{ 'aria-label': '关闭删除确认' }}>
    <Stack>
      <Text>确定删除「{deleting?.Name}」？任务配置和执行历史会被删除，已上传的备份文件会保留。</Text>
      <Group justify="flex-end">
        <Button variant="default" onClick={() => setDeleting(null)} disabled={submitting}>取消</Button>
        <form method="post" action={base} onSubmit={() => setSubmitting(true)}>
          <input type="hidden" name="id" value={deleting?.ID || 0} />
          <input type="hidden" name="action" value="delete" />
          <Button type="submit" color="red" data-danger loading={submitting} leftSection={<Icon glyph={Trash2} />}>删除任务</Button>
        </form>
      </Group>
    </Stack>
  </Modal></>;
}

function RunDetail({ run }: { run: Run }) {
  return <>
    <dl className="run-detail">
      <dt>触发方式</dt><dd>{run.Trigger}</dd>
      <dt>开始</dt><dd>{run.Started || '—'}</dd>
      <dt>结束</dt><dd>{run.Ended || '—'}</dd>
      <dt>耗时</dt><dd>{run.Duration}</dd>
      <dt>对象路径</dt><dd>{run.Key || '—'}{run.Deleted ? '（已轮换）' : ''}</dd>
      <dt>文件大小</dt><dd>{formatFileSize(run.Bytes)}</dd>
    </dl>
    {run.Message && <Alert color={run.Status === '失败' ? 'red' : 'gray'} title="执行信息">{run.Message}</Alert>}
  </>;
}

function History({ view }: { view: BackupView }) {
  const task = view.History;
  const [expanded, setExpanded] = useState(() => view.Detail ? String(view.Detail.ID) : null);
  if (!task) return null;
  const { Detail: detail, Runs: runs } = view;
  const entries = detail && !runs.some(run => run.ID === detail.ID)
    ? [...runs, detail].sort((a, b) => b.ID - a.ID)
    : runs;
  return (
    <Drawer opened onClose={() => window.location.assign(base)} position="right" size="lg"
      title={task.Name + ' · 执行历史'} closeButtonProps={{ 'aria-label': '关闭执行历史' }}>
      <Stack gap="md">
        {entries.length ? <Accordion variant="separated" value={expanded} onChange={setExpanded}>
          {entries.map(run => <Accordion.Item key={run.ID} value={String(run.ID)}>
            <Accordion.Control>
              <span className="history-row">
                <span>
                  <Text component="span" size="sm" fw={600} display="block">#{run.ID} · {run.Trigger}</Text>
                  {run.Started && <Text component="span" size="xs" c="dimmed">{run.Started}</Text>}
                </span>
                <Status run={run} />
              </span>
            </Accordion.Control>
            <Accordion.Panel><RunDetail run={run} /></Accordion.Panel>
          </Accordion.Item>)}
        </Accordion> : <Text c="dimmed">暂无执行记录。</Text>}
        {view.Older > 0 && <Button component="a" variant="default" href={historyLink(task.ID) + '&before=' + view.Older}>更早的记录</Button>}
      </Stack>
    </Drawer>
  );
}

function BackupPage({ initial }: { initial: BackupView }) {
  const [view, setView] = useState(initial);
  const active = !view.Edit && (view.Tasks.some(task => task.Recent.some(isActive)) || view.Runs.some(isActive) ||
    (view.Detail !== null && isActive(view.Detail)));

  useEffect(() => {
    if (!active) return;
    const controller = new AbortController();
    let running = false;
    const refresh = async () => {
      if (running || document.hidden) return;
      running = true;
      const url = new URL(location.href);
      url.searchParams.set('format', 'json');
      try {
        const response = await fetch(url, { signal: controller.signal, redirect: 'error' });
        if (response.ok) setView(await response.json());
      } catch {
        // Intermittent refresh errors leave the last successful view visible.
      } finally {
        running = false;
      }
    };
    const timer = window.setInterval(refresh, 2500);
    return () => { window.clearInterval(timer); controller.abort(); };
  }, [active]);

  const heading = view.Edit ? (view.Edit.ID ? '编辑备份任务' : '新建备份任务') : '备份管理';
  return <>
    <AdminHeader current={base} />
    <main className="workspace">
      <div className="page-heading">
        <div><Title order={1}>{heading}</Title>
          {!view.Edit && <Text c="dimmed" size="sm">{view.Tasks.length} 项任务{active ? ' · 正在执行或排队' : ''}</Text>}
        </div>
        {!view.Edit && view.Tasks.length > 0 && <Button component="a" href={base + '?new=1'} leftSection={<Icon glyph={Plus} />}>新建备份任务</Button>}
      </div>
      {view.Notice && <Alert className="page-notice" role="status">{view.Notice}</Alert>}
      {!view.Edit && view.Error && <Alert className="page-notice" color="red" role="alert">{view.Error}</Alert>}
      {view.Edit ? <TaskEditor task={view.Edit} copyFrom={view.CopyFrom} error={view.Error} /> : <TaskList tasks={view.Tasks} />}
    </main>
    <History view={view} />
  </>;
}

mount<BackupView>('backup-app', initial => <BackupPage initial={initial} />);
