import assert from 'node:assert/strict';
import { test } from 'node:test';
import { addCalendarDays, formatCalendarDate, parseCalendarDate, validCalendarDate } from '../lib/dates.ts';

test('calendar dates must have real days in YYYY-MM-DD format', () => {
  assert.equal(validCalendarDate('2024-02-29'), '2024-02-29');
  for (const date of ['invalid', '2025-02-29', '2025-02-31', '2025-13-01', '2025-01-00', '2025-1-01']) {
    assert.equal(validCalendarDate(date), undefined);
  }
  assert.equal(formatCalendarDate(parseCalendarDate('0099-02-28')), '0099-02-28');
});

test('date navigation falls back safely and advances by calendar days', () => {
  assert.equal(addCalendarDays('invalid', -1), addCalendarDays(undefined, -1));
  assert.equal(addCalendarDays('2024-03-01', -1), '2024-02-29');
  assert.equal(addCalendarDays('2025-03-08', 2), '2025-03-10');
});
