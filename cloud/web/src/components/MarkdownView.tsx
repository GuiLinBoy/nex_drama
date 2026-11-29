import React from 'react';

interface MarkdownViewProps {
  content: string;
  compact?: boolean;
  className?: string;
}

/** Render inline markdown: **bold**, *italic*, `code`, ~~strike~~, [label](href). */
function renderInline(text: string, keyPrefix: string): React.ReactNode[] {
  const nodes: React.ReactNode[] = [];
  // Order matters: code first, then links, bold, strike, italic
  const tokenRe =
    /(`[^`\n]+`)|(\[([^\]]+)\]\((https?:\/\/[^\s)]+)\))|(\*\*([^*\n]+)\*\*)|(~~([^~\n]+)~~)|(\*([^*\n]+)\*)/g;

  let last = 0;
  let idx = 0;
  let match: RegExpExecArray | null;
  while ((match = tokenRe.exec(text)) !== null) {
    if (match.index > last) {
      nodes.push(text.slice(last, match.index));
    }
    const k = `${keyPrefix}-i-${idx++}`;
    if (match[1]) {
      const code = match[1].slice(1, -1);
      nodes.push(
        <code
          key={k}
          className="px-1.5 py-0.5 mx-0.5 rounded bg-zinc-800/90 border border-zinc-700/70 font-mono text-[11px] text-sky-300"
        >
          {code}
        </code>
      );
    } else if (match[2]) {
      nodes.push(
        <a
          key={k}
          href={match[4]}
          target="_blank"
          rel="noopener noreferrer"
          className="text-indigo-400 hover:text-indigo-300 underline underline-offset-2"
        >
          {match[3]}
        </a>
      );
    } else if (match[5]) {
      nodes.push(
        <strong key={k} className="font-semibold text-zinc-100">
          {renderInline(match[6], k)}
        </strong>
      );
    } else if (match[7]) {
      nodes.push(
        <del key={k} className="text-zinc-500 line-through">
          {renderInline(match[8], k)}
        </del>
      );
    } else if (match[9]) {
      nodes.push(
        <em key={k} className="italic text-zinc-200">
          {renderInline(match[10], k)}
        </em>
      );
    }
    last = tokenRe.lastIndex;
  }
  if (last < text.length) {
    nodes.push(text.slice(last));
  }
  return nodes;
}

function splitTableRow(line: string): string[] {
  const trimmed = line.trim().replace(/^\|/, '').replace(/\|$/, '');
  return trimmed.split('|').map((cell) => cell.trim());
}

function isTableSeparator(line: string): boolean {
  const trimmed = line.trim();
  if (!trimmed.includes('|') || !trimmed.includes('-')) return false;
  const cells = splitTableRow(trimmed);
  return cells.length > 0 && cells.every((c) => /^:?-{2,}:?$/.test(c));
}

function isHr(line: string): boolean {
  const t = line.trim();
  return /^(-{3,}|_{3,}|\*{3,}|={5,})$/.test(t);
}

/**
 * Lightweight, XSS-safe Markdown renderer tailored for Nex Drama dark studio UI.
 * Supports headings, bold/italic/code, nested lists, blockquotes, tables, code blocks, and dividers.
 */
export function MarkdownView({ content, compact = false, className = '' }: MarkdownViewProps) {
  const raw = (content || '').replace(/\r\n/g, '\n').trim();
  if (!raw) {
    return <p className="text-xs text-zinc-500 italic">暂无内容</p>;
  }

  const lines = raw.split('\n');
  const blocks: React.ReactNode[] = [];
  let i = 0;
  let blockIdx = 0;

  const isSpecialStart = (ln: string, nextLn?: string): boolean => {
    const t = ln.trim();
    if (!t) return true;
    if (/^#{1,4}\s+/.test(t)) return true;
    if (isHr(t)) return true;
    if (t.startsWith('```')) return true;
    if (t.startsWith('>')) return true;
    if (/^[-*•]\s+/.test(t)) return true;
    if (/^\d+[.)]\s+/.test(t)) return true;
    if (t.includes('|') && nextLn !== undefined && isTableSeparator(nextLn)) return true;
    return false;
  };

  while (i < lines.length) {
    const line = lines[i];
    const trimmed = line.trim();

    if (!trimmed) {
      i++;
      continue;
    }

    const bk = `b-${blockIdx++}`;

    // Fenced code block
    if (trimmed.startsWith('```')) {
      const lang = trimmed.slice(3).trim();
      const codeLines: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith('```')) {
        codeLines.push(lines[i]);
        i++;
      }
      if (i < lines.length) i++;
      blocks.push(
        <div key={bk} className="rounded-lg border border-zinc-800 bg-zinc-950 overflow-hidden my-2">
          {lang && (
            <div className="px-3 py-1 text-[10px] font-mono uppercase text-zinc-500 border-b border-zinc-800/80 bg-zinc-900/50">
              {lang}
            </div>
          )}
          <pre className="p-3 text-[11px] font-mono text-zinc-300 overflow-x-auto leading-relaxed">
            <code>{codeLines.join('\n')}</code>
          </pre>
        </div>
      );
      continue;
    }

    // Horizontal rule
    if (isHr(trimmed)) {
      blocks.push(<hr key={bk} className="border-zinc-800 my-3" />);
      i++;
      continue;
    }

    // Headings
    const headingMatch = trimmed.match(/^(#{1,4})\s+(.+)$/);
    if (headingMatch) {
      const level = headingMatch[1].length;
      const text = headingMatch[2];
      if (level === 1) {
        blocks.push(
          <h1
            key={bk}
            className={`${compact ? 'text-sm' : 'text-base'} font-bold text-zinc-50 pb-2 mb-2 border-b border-zinc-800 tracking-tight`}
          >
            {renderInline(text, bk)}
          </h1>
        );
      } else if (level === 2) {
        blocks.push(
          <h2
            key={bk}
            className={`${compact ? 'text-[13px] mt-3' : 'text-sm mt-4'} font-semibold text-indigo-200 pb-1 border-b border-zinc-800/80 flex items-center gap-1.5`}
          >
            <span className="inline-block w-1 h-3.5 rounded-full bg-indigo-500 shrink-0" />
            <span>{renderInline(text, bk)}</span>
          </h2>
        );
      } else if (level === 3) {
        blocks.push(
          <h3
            key={bk}
            className={`${compact ? 'text-xs mt-2.5' : 'text-[13px] mt-3.5'} font-semibold text-zinc-100`}
          >
            {renderInline(text, bk)}
          </h3>
        );
      } else {
        blocks.push(
          <h4 key={bk} className="text-xs font-semibold text-zinc-300 mt-2">
            {renderInline(text, bk)}
          </h4>
        );
      }
      i++;
      continue;
    }

    // GFM Table
    if (trimmed.includes('|') && i + 1 < lines.length && isTableSeparator(lines[i + 1])) {
      const headers = splitTableRow(trimmed);
      i += 2;
      const rows: string[][] = [];
      while (i < lines.length && lines[i].trim().includes('|') && !isHr(lines[i])) {
        rows.push(splitTableRow(lines[i]));
        i++;
      }
      blocks.push(
        <div key={bk} className="my-2.5 overflow-x-auto rounded-lg border border-zinc-800">
          <table className="w-full text-left border-collapse text-[11px]">
            <thead className="bg-zinc-900/90 text-zinc-200">
              <tr>
                {headers.map((h, ci) => (
                  <th key={ci} className="px-2.5 py-2 font-semibold border-b border-zinc-800 whitespace-nowrap">
                    {renderInline(h, `${bk}-th-${ci}`)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-zinc-800/70">
              {rows.map((row, ri) => (
                <tr key={ri} className={ri % 2 === 1 ? 'bg-zinc-900/30' : 'bg-zinc-950/30'}>
                  {headers.map((_, ci) => (
                    <td key={ci} className="px-2.5 py-1.5 text-zinc-300 align-top leading-relaxed">
                      {renderInline((row[ci] || '').replace(/<br\s*\/?>/gi, ' · '), `${bk}-r${ri}-c${ci}`)}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      );
      continue;
    }

    // Blockquote
    if (trimmed.startsWith('>')) {
      const quoteLines: string[] = [];
      while (i < lines.length && lines[i].trim().startsWith('>')) {
        quoteLines.push(lines[i].trim().replace(/^>\s?/, ''));
        i++;
      }
      blocks.push(
        <blockquote
          key={bk}
          className="my-2 pl-3 pr-2.5 py-2 border-l-2 border-indigo-500/80 bg-indigo-950/20 rounded-r-lg text-xs text-zinc-300 leading-relaxed space-y-1"
        >
          {quoteLines.map((ql, qi) => (
            <p key={qi}>{renderInline(ql, `${bk}-q-${qi}`)}</p>
          ))}
        </blockquote>
      );
      continue;
    }

    // Unordered list (supports 2+ space indentation for nested items)
    if (/^[-*•]\s+/.test(trimmed)) {
      const items: Array<{ indent: number; text: string }> = [];
      while (i < lines.length && /^\s*[-*•]\s+/.test(lines[i])) {
        const m = lines[i].match(/^(\s*)[-*•]\s+(.*)$/);
        if (m) {
          items.push({ indent: m[1].length, text: m[2] });
        }
        i++;
      }
      blocks.push(
        <ul key={bk} className="space-y-1.5 my-1.5">
          {items.map((it, li) => {
            const nested = it.indent >= 2;
            return (
              <li
                key={li}
                className={`flex items-start gap-2 text-xs text-zinc-300 leading-relaxed ${nested ? 'pl-4' : ''}`}
              >
                <span
                  className={`mt-2 w-1.5 h-1.5 rounded-full shrink-0 ${
                    nested ? 'border border-zinc-500 bg-transparent' : 'bg-indigo-400/80'
                  }`}
                />
                <span className="flex-1 break-words">{renderInline(it.text, `${bk}-ul-${li}`)}</span>
              </li>
            );
          })}
        </ul>
      );
      continue;
    }

    // Ordered list
    if (/^\d+[.)]\s+/.test(trimmed)) {
      const items: Array<{ num: string; text: string }> = [];
      while (i < lines.length && /^\s*\d+[.)]\s+/.test(lines[i])) {
        const m = lines[i].match(/^\s*(\d+)[.)]\s+(.*)$/);
        if (m) {
          items.push({ num: m[1], text: m[2] });
        }
        i++;
      }
      blocks.push(
        <ol key={bk} className="space-y-1.5 my-1.5">
          {items.map((it, li) => (
            <li key={li} className="flex items-start gap-2 text-xs text-zinc-300 leading-relaxed">
              <span className="font-mono text-[11px] text-indigo-400/90 min-w-[1.25rem] text-right shrink-0 mt-0.5">
                {it.num}.
              </span>
              <span className="flex-1 break-words">{renderInline(it.text, `${bk}-ol-${li}`)}</span>
            </li>
          ))}
        </ol>
      );
      continue;
    }

    // Bracket section headers like 【戏眼】 or 【Clip00001｜...】
    if (/^【[^】]+】$/.test(trimmed)) {
      blocks.push(
        <div
          key={bk}
          className="mt-3 mb-1 text-xs font-semibold text-amber-300/95 tracking-wide"
        >
          {trimmed}
        </div>
      );
      i++;
      continue;
    }

    // Normal paragraph (merge consecutive plain lines)
    const paraLines: string[] = [trimmed];
    i++;
    while (i < lines.length && !isSpecialStart(lines[i], lines[i + 1])) {
      paraLines.push(lines[i].trim());
      i++;
    }
    blocks.push(
      <p key={bk} className="text-xs text-zinc-300 leading-6 break-words">
        {paraLines.map((pl, pi) => (
          <React.Fragment key={pi}>
            {pi > 0 && <br />}
            {renderInline(pl, `${bk}-p-${pi}`)}
          </React.Fragment>
        ))}
      </p>
    );
  }

  return <div className={`space-y-2 ${className}`}>{blocks}</div>;
}

/** Strip raw markdown punctuation for concise single/two-line card summaries. */
export function stripMarkdownPreview(text: string): string {
  return (text || '')
    .replace(/\r\n/g, '\n')
    .replace(/^#{1,6}\s+/gm, '')
    .replace(/[*`~>]/g, '')
    .replace(/\n+/g, ' · ')
    .replace(/\s+/g, ' ')
    .trim();
}
