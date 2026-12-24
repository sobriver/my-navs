export type Task = {
  ID: number;
  Name: string;
  Source: string;
  Provider: string;
  Bucket: string;
  StorageDir: string;
  Region: string;
  Class: string;
  Prefix: string;
  Cron: string;
  Keep: number;
  HasCredentials: boolean;
  Type: 'directory' | 'mariadb' | 'hermes';
  Hermes: {
    Host: string; Port: number; User: string; Auth: 'password' | 'key'; Fingerprint: string;
    Home: string; Command: string; HasSecret: boolean;
  } | null;
  MariaDB: { Host: string; Port: number; User: string; Database: string; HasPassword: boolean } | null;
};

export type Run = {
  ID: number;
  TaskID: number;
  Trigger: string;
  Started: string;
  Ended: string;
  Status: string;
  Message: string;
  Key: string;
  Duration: string;
  Bytes: number;
  Deleted: boolean;
};

export type TaskRow = Task & { Next: string; Recent: Run[] };

export type BackupView = {
  Error: string;
  Notice: string;
  Tasks: TaskRow[];
  Edit: Task | null;
  History: Task | null;
  CopyFrom: number;
  Older: number;
  Runs: Run[];
  Detail: Run | null;
};
