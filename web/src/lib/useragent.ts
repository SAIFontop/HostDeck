export type DeviceKind = 'desktop' | 'mobile' | 'tablet' | 'cli';
export type ParsedUA = { browser: string; os: string; device: DeviceKind };

/** Small, dependency-free user-agent parser good enough for a sessions list. */
export function parseUserAgent(ua: string): ParsedUA {
  const s = ua || '';
  let browser = 'Unknown browser';
  let m: RegExpMatchArray | null;
  if ((m = s.match(/Edg(?:e|A|iOS)?\/(\d+)/))) browser = `Edge ${m[1]}`;
  else if ((m = s.match(/OPR\/(\d+)/))) browser = `Opera ${m[1]}`;
  else if ((m = s.match(/SamsungBrowser\/(\d+)/))) browser = `Samsung Internet ${m[1]}`;
  else if ((m = s.match(/Firefox\/(\d+)/)) || (m = s.match(/FxiOS\/(\d+)/))) browser = `Firefox ${m[1]}`;
  else if ((m = s.match(/CriOS\/(\d+)/))) browser = `Chrome ${m[1]}`;
  else if ((m = s.match(/Chrome\/(\d+)/))) browser = `Chrome ${m[1]}`;
  else if ((m = s.match(/Version\/(\d+)[.\d]* .*Safari/))) browser = `Safari ${m[1]}`;
  else if ((m = s.match(/curl\/([\d.]+)/))) browser = `curl ${m[1]}`;
  else if (/HostDeck-CLI/i.test(s)) browser = 'HostDeck CLI';

  let os = 'Unknown OS';
  if ((m = s.match(/Windows NT (\d+\.\d+)/))) {
    os = m[1] === '10.0' ? 'Windows' : m[1] === '6.3' ? 'Windows 8.1' : m[1] === '6.1' ? 'Windows 7' : 'Windows';
  } else if ((m = s.match(/iPhone OS (\d+)/))) os = `iOS ${m[1]}`;
  else if ((m = s.match(/iPad.*OS (\d+)/))) os = `iPadOS ${m[1]}`;
  else if ((m = s.match(/Android (\d+)/))) os = `Android ${m[1]}`;
  else if (/Mac OS X/.test(s)) os = 'macOS';
  else if (/CrOS/.test(s)) os = 'ChromeOS';
  else if (/Ubuntu/.test(s)) os = 'Ubuntu';
  else if (/Linux/.test(s)) os = 'Linux';

  let device: DeviceKind = 'desktop';
  if (/iPad|Tablet/.test(s) || (/Android/.test(s) && !/Mobile/.test(s))) device = 'tablet';
  else if (/Mobi|iPhone|Android/.test(s)) device = 'mobile';
  else if (/curl|HostDeck-CLI|Go-http-client|python-requests/i.test(s)) device = 'cli';

  return { browser, os, device };
}
