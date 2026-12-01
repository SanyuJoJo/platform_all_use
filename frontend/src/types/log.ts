// 代理（SSL / TCPS）日志相关类型。
//
// 字段与后端 internal/loghub 的 JSON 输出保持一致：
// 改字段名要先改后端，否则页面上的列会变空。

export type ProxyLogKind = 'access' | 'error';

export type ProxyLogLevel = 'info' | 'warn' | 'error';

export interface ProxyLogEntry {
  /** RFC3339 时间；历史文本日志解析不出来时可能为空。 */
  time?: string;
  level: ProxyLogLevel;
  requestId?: string;
  client?: string;
  method?: string;
  uri?: string;
  status?: number;
  /** 供列表直接显示的摘要。 */
  message: string;
  /** 原始行，便于复制排查。 */
  raw: string;
}

export interface ProxyLogResult {
  path: string;
  kind: ProxyLogKind;
  entries: ProxyLogEntry[];
  /** 实际解析的行数。 */
  scanned: number;
  /** 过滤命中的行数（可能大于 entries 长度）。 */
  matched: number;
  /** 文件太大，只读取了尾部。 */
  truncated: boolean;
  bytesRead: number;
  size: number;
  modTime: string;
}

export interface ProxyLogFile {
  serviceId: string;
  kind: ProxyLogKind;
  size: number;
  modTime: string;
}

export interface ProxyLogQuery {
  kind?: ProxyLogKind;
  /** 返回最后 N 条。 */
  tail?: number;
  keyword?: string;
  level?: ProxyLogLevel | '';
}
