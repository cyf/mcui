import { Alert, Button, Card, Checkbox, Form, Input, Select, Space, Switch, Tooltip, Typography, message } from 'antd';
import { ArrowDownOutlined, ArrowUpOutlined, DeleteOutlined, PlusOutlined } from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { apiRequest, type NodeItem } from './api';
import { useI18n } from './i18n';

interface StatusSettings {
  title: string;
  enabled: boolean;
  theme: 'system' | 'light' | 'dark';
  layout: 'cards' | 'list';
  cpu: boolean;
  memory: boolean;
  disk: boolean;
  nodes: { nodeId: number; alias: string }[];
}

const endpoint = '/api/settings/public-status';

export default function StatusSettingsPanel() {
  const { tx } = useI18n();
  const qc = useQueryClient();
  const [form] = Form.useForm<StatusSettings>();
  const settings = useQuery({ queryKey: [endpoint], queryFn: () => apiRequest<StatusSettings>(endpoint), refetchOnWindowFocus: false });
  const nodes = useQuery({ queryKey: ['nodes'], queryFn: () => apiRequest<NodeItem[]>('/api/nodes') });
  const save = useMutation({
    mutationFn: (values: StatusSettings) => apiRequest<StatusSettings>(endpoint, { method: 'PUT', body: JSON.stringify(values) }),
    onSuccess: (value) => {
      qc.setQueryData([endpoint], value);
      form.setFieldsValue(value);
      message.success(tx('状态页设置已保存', 'Status page settings saved'));
    },
    onError: (error: Error) => message.error(error.message),
  });
  if (settings.isError) return <Alert showIcon type="error" title={tx('无法加载状态页设置', 'Cannot load status page settings')} />;
  return (
    <Card className="mcui-card" size="small" loading={!settings.data} title={tx('公开状态页', 'Public status page')}
      extra={settings.data?.enabled && <a href="/status" target="_blank" rel="noreferrer">{tx('查看线上页面', 'View live page')}</a>}>
      {settings.data && <Form form={form} layout="vertical" initialValues={settings.data} onFinish={save.mutate} disabled={save.isPending}>
        <Alert type="warning" showIcon style={{ marginBottom: 14 }}
          title={tx('开启后，任何人均可访问主控根路径 /status（不含面板安全路径）。', 'Enabling publishes /status at the server root, outside the panel base path.')}
          description={tx('仅展示所选启用节点的公开别名、在线状态及下方勾选的百分比。请勿将内部名称、地址或凭据填入标题和别名。', 'Only public aliases, connectivity and selected percentages for enabled nodes are shown. Keep internal names, addresses and secrets out of titles and aliases.')} />
        <div className="mcui-form-grid-1-auto">
          <Form.Item name="title" label={tx('公开标题', 'Public title')} rules={[{ required: true, whitespace: true }]}><Input maxLength={80} /></Form.Item>
          <Form.Item name="enabled" valuePropName="checked" label={tx('允许公开访问', 'Allow public access')}><Switch /></Form.Item>
        </div>
        <div className="mcui-form-grid-2">
          <Form.Item name="layout" label={tx('布局', 'Layout')}><Select options={[
            { value: 'cards', label: tx('卡片', 'Cards') }, { value: 'list', label: tx('列表', 'List') },
          ]} /></Form.Item>
          <Form.Item name="theme" label={tx('主题', 'Theme')}><Select options={[
            { value: 'system', label: tx('跟随系统', 'System') }, { value: 'light', label: tx('浅色', 'Light') }, { value: 'dark', label: tx('深色', 'Dark') },
          ]} /></Form.Item>
        </div>
        <Typography.Paragraph strong style={{ marginBottom: 8 }}>{tx('公开指标', 'Public metrics')}</Typography.Paragraph>
        <Space wrap size="middle" style={{ marginBottom: 16 }}>
          {(['cpu', 'memory', 'disk'] as const).map((key) => <Form.Item key={key} name={key} valuePropName="checked" style={{ marginBottom: 0 }}>
            <Checkbox>{{ cpu: 'CPU %', memory: tx('内存 %', 'Memory %'), disk: tx('磁盘 %', 'Disk %') }[key]}</Checkbox>
          </Form.Item>)}
        </Space>
        <Typography.Paragraph strong style={{ marginBottom: 8 }}>{tx('展示节点与顺序', 'Published servers and order')}</Typography.Paragraph>
        <Form.List name="nodes">
          {(fields, { add, remove, move }) => <>
            {fields.map(({ key, name }) => (
              <div key={key} style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap', marginBottom: 10 }}>
                <Form.Item name={[name, 'nodeId']} style={{ flex: '1 1 180px', margin: 0 }} rules={[{ required: true }]}>
                  <Select placeholder={tx('选择节点', 'Select node')} loading={nodes.isLoading}
                    options={(nodes.data ?? []).map((node) => ({ value: node.id, label: node.name, disabled: !node.enabled }))} />
                </Form.Item>
                <Form.Item name={[name, 'alias']} style={{ flex: '1 1 180px', margin: 0 }} rules={[{ required: true, whitespace: true }]}>
                  <Input maxLength={48} placeholder={tx('公开别名', 'Public alias')} />
                </Form.Item>
                <Space size={4}>
                  <Tooltip title={tx('上移', 'Move up')}>
                    <Button icon={<ArrowUpOutlined />} aria-label={tx('上移', 'Move up')} disabled={!name || save.isPending} onClick={() => move(name, name - 1)} />
                  </Tooltip>
                  <Tooltip title={tx('下移', 'Move down')}>
                    <Button icon={<ArrowDownOutlined />} aria-label={tx('下移', 'Move down')} disabled={name === fields.length - 1 || save.isPending} onClick={() => move(name, name + 1)} />
                  </Tooltip>
                  <Tooltip title={tx('移除', 'Remove')}>
                    <Button danger icon={<DeleteOutlined />} aria-label={tx('移除', 'Remove')} onClick={() => remove(name)} />
                  </Tooltip>
                </Space>
              </div>
            ))}
            <Button type="dashed" icon={<PlusOutlined />} onClick={() => add()} disabled={fields.length >= 100 || save.isPending}>{tx('添加节点', 'Add server')}</Button>
          </>}
        </Form.List>
        <Button style={{ marginTop: 18, display: 'block' }} htmlType="submit" type="primary" loading={save.isPending}>{tx('保存设置', 'Save settings')}</Button>
      </Form>}
    </Card>
  );
}
