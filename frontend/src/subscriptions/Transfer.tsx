import { useRef, useState } from 'react';
import { Alert, Button, Checkbox, Modal, message } from 'antd';
import { DownloadOutlined, UploadOutlined } from '@ant-design/icons';
import { apiRequest } from '../api';
import { useI18n } from '../i18n';
import { optionsDraft, type ProfileOptions, type Template } from './model';

interface Settings extends Template { groupName: string; mixedPort: number; testUrl: string; intervalSeconds: number }
type FileData = { version: 1; kind: 'mcui-template'; template: Settings } | { version: 1; kind: 'mcui-options'; options: ProfileOptions };
type ExportProps = { template: Settings; options?: never } | { template?: never; options: ProfileOptions };
type ImportProps = { kind: 'mcui-template'; apply: (settings: Settings) => void } | { kind: 'mcui-options'; apply: (options: ProfileOptions) => void };

// Project only portable settings, never the parent profile, IDs, secret or sources.
function portable(props: ExportProps, includeURLs: boolean) {
  if (props.template) {
    const { name, format, groupName, mixedPort, intervalSeconds, testUrl } = props.template;
    return { version: 1, kind: 'mcui-template', template: { name, format, groupName, mixedPort, intervalSeconds, testUrl: includeURLs ? testUrl : undefined } };
  }
  const options = optionsDraft(props.options);
  if (!includeURLs) {
    options.clashOverride = '';
    if (options.clashRouting) options.clashRouting.providers = [];
  }
  return { version: 1, kind: 'mcui-options', options };
}

export function ExportSettings(props: ExportProps) {
  const { tx } = useI18n();
  const [open, setOpen] = useState(false);
  const [includeURLs, setIncludeURLs] = useState(false);
  const content = open ? JSON.stringify(portable(props, includeURLs), null, 2) : '';
  const [checking, setChecking] = useState(false);
  const download = async () => {
    const file = new Blob([content], { type: 'application/json' });
    if (file.size > 256 * 1024) return message.error(tx('文件超过 256 KiB', 'File exceeds 256 KiB'));
    // Validate the exact redacted draft, not the last saved profile. An
    // incomplete rename expression in the editor must not produce a dead file.
    setChecking(true);
    try {
      await apiRequest('/api/subscriptions/transfer/preview', { method: 'POST', body: content });
    } catch (err) {
      message.error(tx('无法导出，请先修正配置：', 'Cannot export until validated: ') + (err instanceof Error ? err.message : 'JSON'));
      return;
    } finally { setChecking(false); }
    const link = document.createElement('a');
    link.href = URL.createObjectURL(file);
    link.download = props.template ? `mcui-${props.template.format}-template.json` : 'mcui-profile-options.json';
    link.click();
    window.setTimeout(() => URL.revokeObjectURL(link.href), 1000);
    setOpen(false);
  };
  return <>
    <Button size="small" icon={<DownloadOutlined />} onClick={() => { setIncludeURLs(false); setOpen(true); }}>
      {props.template ? tx('导出', 'Export') : tx('导出处理规则', 'Export rules')}
    </Button>
    {open && <Modal open title={tx('核对导出内容', 'Review export')} okText={tx('下载 JSON', 'Download JSON')} cancelText={tx('取消', 'Cancel')}
      onOk={download} confirmLoading={checking} onCancel={() => { if (!checking) setOpen(false); }}>
      <div className="sub-rows">
        <Alert type={includeURLs ? 'warning' : 'info'} showIcon title={tx('不包含客户端、来源、节点或分享密钥。分享前请检查自定义文本及地址。',
          'Excludes clients, sources, nodes and share secrets. Check custom text and URLs before sharing.')} />
        <Checkbox disabled={checking} checked={includeURLs} onChange={e => setIncludeURLs(e.target.checked)}>{props.template
          ? tx('包含自定义测速地址（默认使用内置地址）', 'Include custom test URL (otherwise use built-in URL)')
          : tx('包含远程规则集与 YAML 覆写（可能含敏感地址）', 'Include providers and YAML overrides (may contain sensitive URLs)')}</Checkbox>
        <pre className="code-box mono" style={{ maxHeight: '45vh', overflow: 'auto' }}>{content}</pre>
      </div>
    </Modal>}
  </>;
}

export function ImportSettings(props: ImportProps) {
  const { tx } = useI18n();
  const input = useRef<HTMLInputElement>(null);
  const [busy, setBusy] = useState(false);
  const [file, setFile] = useState<FileData>();
  const read = async (source: File) => {
    if (source.size > 256 * 1024) return message.error(tx('文件超过 256 KiB', 'File exceeds 256 KiB'));
    setBusy(true);
    try {
      const result = await apiRequest<FileData>('/api/subscriptions/transfer/preview', { method: 'POST', body: await source.text() });
      if (result.kind !== props.kind) return message.error(tx('文件类型不匹配', 'Wrong file type'));
      setFile(result);
    } catch (err) {
      message.error(tx('导入失败，请检查文件：', 'Could not import: ') + (err instanceof Error ? err.message : 'JSON'));
    } finally { setBusy(false); }
  };
  const apply = () => {
    if (props.kind === 'mcui-template' && file?.kind === props.kind) props.apply({ ...file.template, id: 0 });
    if (props.kind === 'mcui-options' && file?.kind === props.kind) props.apply(optionsDraft(file.options));
    setFile(undefined);
  };
  return <>
    <input ref={input} hidden style={{ display: 'none' }} type="file" accept=".json,application/json" onChange={e => {
      const source = e.target.files?.[0];
      e.target.value = '';
      if (source) void read(source);
    }} />
    <Button size={props.kind === 'mcui-options' ? 'small' : 'middle'} loading={busy} icon={<UploadOutlined />} onClick={() => input.current?.click()}>
      {props.kind === 'mcui-template' ? tx('导入模板', 'Import template') : tx('导入处理规则', 'Import rules')}
    </Button>
    {file && <Modal open title={tx('导入预览', 'Import preview')} okText={tx('载入草稿', 'Load draft')} cancelText={tx('取消', 'Cancel')}
      onOk={apply} onCancel={() => setFile(undefined)}>
      <Alert type="warning" showIcon title={file.kind === 'mcui-template'
        ? tx('将新建模板草稿，不覆盖已有模板。请核实测速地址。', 'Creates a new draft without overwriting templates. Check the test URL.')
        : tx('将替换草稿中的筛选、改名、分流和覆写，不修改来源、模板或分享设置。请核实所有规则和地址。',
          'Replaces draft filters, names, routing and overrides only. Sources, template and sharing stay unchanged. Verify rules and URLs.')} />
      <pre className="code-box mono" style={{ maxHeight: '45vh', overflow: 'auto' }}>{JSON.stringify(file, null, 2)}</pre>
    </Modal>}
  </>;
}
