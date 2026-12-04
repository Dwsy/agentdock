import assert from 'node:assert/strict';
import test from 'node:test';
import type { PrivacyRecord } from '../api.ts';
import { filterPrivacyRecords, formatLifetime, kindLabel, scopeLabel } from './privacyUtils.ts';

test('formatLifetime converts clean hour durations into days', () => {
  assert.equal(formatLifetime('720h0m0s'), '30 天');
  assert.equal(formatLifetime('48h'), '2 天');
  assert.equal(formatLifetime('12h0m0s'), '12 小时');
  assert.equal(formatLifetime('30m0s'), '30m0s');
  assert.equal(formatLifetime(''), '-');
});

test('scopeLabel and kindLabel map known keys and preserve unknown values', () => {
  assert.equal(scopeLabel('manual-llm'), '手动推理');
  assert.equal(scopeLabel('mcp-gateway'), 'MCP 调用');
  assert.equal(scopeLabel('console'), '手动测试');
  assert.equal(scopeLabel('custom-agent'), 'custom-agent');
  assert.equal(kindLabel('EMAIL'), '邮箱');
  assert.equal(kindLabel('CUSTOM'), 'CUSTOM');
});

test('filterPrivacyRecords matches server, kind label, placeholder, and original text', () => {
  const records: PrivacyRecord[] = [
    {
      at: '2026-12-03T05:00:00Z',
      agent: 'mcp',
      server: 'github',
      tool: 'create_issue',
      kinds: { EMAIL: 1 },
      placeholders: ['⟨AD_PRIVATE_1⟩'],
      originals: { '⟨AD_PRIVATE_1⟩': 'alice@example.com' },
      total: 1,
    },
    {
      at: '2026-12-03T05:01:00Z',
      agent: 'manual',
      kinds: { PHONE: 1 },
      placeholders: ['⟨AD_PRIVATE_2⟩'],
      originals: {},
      total: 1,
    },
  ];
  assert.equal(filterPrivacyRecords(records, '').length, 2);
  assert.equal(filterPrivacyRecords(records, 'alice').length, 1);
  assert.equal(filterPrivacyRecords(records, '邮箱').length, 1);
  assert.equal(filterPrivacyRecords(records, 'github').length, 1);
  assert.equal(filterPrivacyRecords(records, '手动推理').length, 1);
  assert.equal(filterPrivacyRecords(records, 'AD_PRIVATE_2').length, 1);
});
