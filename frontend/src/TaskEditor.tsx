import { Alert, Button, Group, NativeSelect, PasswordInput, TextInput } from '@mantine/core';
import { useState } from 'react';
import { CalendarClock, Database, FolderOpen, Save } from 'lucide-react';
import { Icon } from './Icon';
import { HermesFields } from './HermesFields';
import type { Task } from './types';

export function TaskEditor({ task, copyFrom, error }: { task: Task; copyFrom: number; error: string }) {
  const [saving, setSaving] = useState(false);
  const [type, setType] = useState(task.Type);
  const credentialPlaceholder = task.HasCredentials ? '已配置，留空沿用' : undefined;
  return (
    <form method="post" action="/admin/backups" className="editor" onSubmit={() => setSaving(true)}>
      <input type="hidden" name="action" value="save" />
      <input type="hidden" name="id" value={task.ID} />
      {copyFrom > 0 && <input type="hidden" name="copy_from" value={copyFrom} />}
      {error && <Alert color="red" title="无法保存任务" role="alert">{error}</Alert>}
      <fieldset className="editor-section">
        <legend><span className="icon-label"><Icon glyph={FolderOpen} />备份内容</span></legend>
        <div className="field-grid">
          <TextInput name="name" label="任务名称" defaultValue={task.Name} maxLength={100} required />
          <NativeSelect name="type" label="任务类型" value={type}
            onChange={(event) => setType(event.currentTarget.value as Task['Type'])}
            data={[{ value: 'directory', label: '目录备份' }, { value: 'mariadb', label: 'MariaDB 备份' },
              { value: 'hermes', label: 'Hermes Agent 备份' }]} />
          {type === 'directory' ? (
            <TextInput name="source" label="服务器源目录" defaultValue={task.Source} placeholder="/backup-sources/files" required />
          ) : type === 'hermes' ? <HermesFields saved={task.Hermes} /> : <>
            <TextInput name="mariadb_host" label="数据库主机" defaultValue={task.MariaDB?.Host ?? 'mariadb'} required />
            <TextInput type="number" name="mariadb_port" label="数据库端口" defaultValue={task.MariaDB?.Port || 3306} min={1} max={65535} required />
            <TextInput name="mariadb_user" label="备份用户名" defaultValue={task.MariaDB?.User} required />
            <PasswordInput name="mariadb_password" label="数据库密码" autoComplete="new-password"
              placeholder={task.MariaDB?.HasPassword ? '连接信息不变时可留空' : undefined}
              visibilityToggleButtonProps={{ 'aria-label': '切换数据库密码可见性' }} required={!task.MariaDB?.HasPassword} />
            <TextInput name="mariadb_database" label="数据库名称" defaultValue={task.MariaDB?.Database} maxLength={64}
              description="留空导出备份账号可访问的所有数据库" />
          </>}
        </div>
      </fieldset>

      <fieldset className="editor-section">
        <legend><span className="icon-label"><Icon glyph={Database} />存储目标</span></legend>
        <div className="field-grid">
          <NativeSelect name="provider" label="对象存储" defaultValue={task.Provider || 'aws'} data={[
            { value: 'aws', label: 'Amazon S3' }, { value: 'oss', label: '阿里云 OSS' }, { value: 'cos', label: '腾讯云 COS' },
          ]} />
          <NativeSelect name="class" label="存储类型" defaultValue={task.Class || 'archive'} data={[
            { value: 'standard', label: '标准存储' }, { value: 'archive', label: '归档' }, { value: 'deep', label: '冷归档 / 深度归档' },
          ]} />
          <TextInput name="bucket" label="存储桶" defaultValue={task.Bucket} required />
          <TextInput name="region" label="区域" defaultValue={task.Region} placeholder="例如 ap-guangzhou" required />
          <TextInput name="storage_dir" label="存储目录" defaultValue={task.StorageDir} required
            placeholder="例如 backups/photos" description="填写 / 保存到存储桶根目录" inputWrapperOrder={['label', 'input', 'description', 'error']} />
          <TextInput name="access_key_id" label="访问密钥 ID" autoComplete="off" spellCheck={false}
            placeholder={credentialPlaceholder} required={!task.HasCredentials} />
          <PasswordInput name="secret_access_key" label="访问密钥" autoComplete="new-password"
            visibilityToggleButtonProps={{ 'aria-label': '切换访问密钥可见性' }}
            placeholder={credentialPlaceholder} required={!task.HasCredentials} />
          <PasswordInput name="session_token" label="会话令牌" description="使用临时凭据时填写"
            inputWrapperOrder={['label', 'input', 'description', 'error']}
            visibilityToggleButtonProps={{ 'aria-label': '切换会话令牌可见性' }} autoComplete="off" />
        </div>
      </fieldset>

      <fieldset className="editor-section">
        <legend><span className="icon-label"><Icon glyph={CalendarClock} />备份计划与保留</span></legend>
        <div className="field-grid">
          <TextInput name="cron" label="Cron 表达式" defaultValue={task.Cron}
            inputWrapperOrder={['label', 'input', 'description', 'error']}
            description="使用系统时区。0 3 * * * 表示每天凌晨 3 点。" required />
          <TextInput type="number" name="keep" label="保留份数" defaultValue={task.Keep} min={1} max={10000} required />
          <TextInput name="prefix" label="文件名前缀" defaultValue={task.Prefix} required />
        </div>
      </fieldset>
      <Group justify="flex-end">
        <Button component="a" href="/admin/backups" variant="default">取消</Button>
        <Button type="submit" loading={saving} leftSection={<Icon glyph={Save} />}>保存任务</Button>
      </Group>
    </form>
  );
}
