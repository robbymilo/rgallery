import { Memory } from '../types';
import { browserTimezone } from '../lib/dates';

export async function getMemories(date?: string): Promise<Memory[]> {
  const url = new URL('/api/memories', window.location.origin);
  url.searchParams.set('timezone', browserTimezone());
  if (date) {
    url.searchParams.append('date', date);
  }
  const res = await fetch(url.toString());
  if (!res.ok) {
    throw new Error(`API Error: ${res.status}`);
  }
  const data: Memory[] = await res.json();
  return Array.isArray(data) ? data : [];
}
