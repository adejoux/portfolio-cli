// Safe, dependency-free Markdown renderer used by the Portfolio web UI.
// Raw HTML is intentionally escaped. The supported subset covers the Markdown
// constructs used most often in GitLab issues/epics: headings, paragraphs,
// emphasis, links, code, blockquotes, lists/tasks, horizontal rules and tables.

export function renderMarkdown(markdown = '') {
  const source = String(markdown ?? '').replace(/\r\n?/g, '\n');
  if (!source.trim()) return '';

  const lines = source.split('\n');
  const out = [];
  let i = 0;

  const isFence = (line) => /^\s*(```+|~~~+)\s*([\w.+-]*)\s*$/.exec(line);
  const isHeading = (line) => /^\s{0,3}#{1,6}\s+/.test(line);
  const isHR = (line) => /^\s{0,3}((\*\s*){3,}|(-\s*){3,}|(_\s*){3,})\s*$/.test(line);
  const isQuote = (line) => /^\s{0,3}>\s?/.test(line);
  const isUL = (line) => /^\s{0,3}[-+*]\s+/.test(line);
  const isOL = (line) => /^\s{0,3}\d+[.)]\s+/.test(line);
  const isTableSeparator = (line) => {
    const cells = splitTableRow(line);
    return cells.length > 0 && cells.every((cell) => /^:?-{3,}:?$/.test(cell.trim()));
  };
  const beginsBlock = (index) => {
    const line = lines[index] ?? '';
    if (!line.trim()) return true;
    if (isFence(line) || isHeading(line) || isHR(line) || isQuote(line) || isUL(line) || isOL(line)) return true;
    return index + 1 < lines.length && line.includes('|') && isTableSeparator(lines[index + 1] ?? '');
  };

  while (i < lines.length) {
    const line = lines[i];

    if (!line.trim()) {
      i++;
      continue;
    }

    const fence = isFence(line);
    if (fence) {
      const marker = fence[1][0];
      const minLen = fence[1].length;
      const language = fence[2] || '';
      const code = [];
      i++;
      while (i < lines.length) {
        const close = new RegExp(`^\\s*${escapeRegExp(marker)}{${minLen},}\\s*$`);
        if (close.test(lines[i])) {
          i++;
          break;
        }
        code.push(lines[i]);
        i++;
      }
      const languageClass = language ? ` class="language-${escapeAttr(language)}"` : '';
      out.push(`<pre class="md-code-block"><code${languageClass}>${escapeHtml(code.join('\n'))}</code></pre>`);
      continue;
    }

    const heading = /^\s{0,3}(#{1,6})\s+(.+?)\s*#*\s*$/.exec(line);
    if (heading) {
      const level = heading[1].length;
      out.push(`<h${level}>${renderInline(heading[2])}</h${level}>`);
      i++;
      continue;
    }

    if (isHR(line)) {
      out.push('<hr>');
      i++;
      continue;
    }

    if (isQuote(line)) {
      const quote = [];
      while (i < lines.length && (isQuote(lines[i]) || !lines[i].trim())) {
        if (!lines[i].trim()) quote.push('');
        else quote.push(lines[i].replace(/^\s{0,3}>\s?/, ''));
        i++;
      }
      out.push(`<blockquote>${renderMarkdown(quote.join('\n'))}</blockquote>`);
      continue;
    }

    if (i + 1 < lines.length && line.includes('|') && isTableSeparator(lines[i + 1])) {
      const headers = splitTableRow(line);
      const alignments = splitTableRow(lines[i + 1]).map(tableAlignment);
      i += 2;
      const rows = [];
      while (i < lines.length && lines[i].trim() && lines[i].includes('|') && !beginsNonTableBlock(lines[i])) {
        rows.push(splitTableRow(lines[i]));
        i++;
      }
      const head = headers.map((cell, index) =>
        `<th${alignmentAttr(alignments[index])}>${renderInline(cell.trim())}</th>`
      ).join('');
      const body = rows.map((row) => `<tr>${headers.map((_, index) =>
        `<td${alignmentAttr(alignments[index])}>${renderInline((row[index] ?? '').trim())}</td>`
      ).join('')}</tr>`).join('');
      out.push(`<div class="md-table-wrap"><table><thead><tr>${head}</tr></thead><tbody>${body}</tbody></table></div>`);
      continue;
    }

    if (isUL(line) || isOL(line)) {
      const ordered = isOL(line);
      const tag = ordered ? 'ol' : 'ul';
      const items = [];
      while (i < lines.length) {
        const match = ordered
          ? /^\s{0,3}\d+[.)]\s+(.+)$/.exec(lines[i])
          : /^\s{0,3}[-+*]\s+(.+)$/.exec(lines[i]);
        if (!match) break;

        let content = match[1];
        const continuation = [];
        i++;
        while (
          i < lines.length &&
          lines[i].trim() &&
          !isUL(lines[i]) &&
          !isOL(lines[i]) &&
          !isFence(lines[i]) &&
          !isHeading(lines[i]) &&
          !isHR(lines[i]) &&
          !isQuote(lines[i])
        ) {
          continuation.push(lines[i].trim());
          i++;
        }
        if (continuation.length) content += ' ' + continuation.join(' ');

        const task = /^\[([ xX])\]\s+(.+)$/.exec(content);
        if (task) {
          const checked = task[1].toLowerCase() === 'x';
          items.push(`<li class="task-list-item"><input type="checkbox" disabled${checked ? ' checked' : ''}> <span>${renderInline(task[2])}</span></li>`);
        } else {
          items.push(`<li>${renderInline(content)}</li>`);
        }
      }
      const cls = items.some((item) => item.includes('task-list-item')) ? ' class="task-list"' : '';
      out.push(`<${tag}${cls}>${items.join('')}</${tag}>`);
      continue;
    }

    const paragraph = [line.trim()];
    i++;
    while (i < lines.length && !beginsBlock(i)) {
      paragraph.push(lines[i].trim());
      i++;
    }
    out.push(`<p>${renderInline(paragraph.join('\n'))}</p>`);
  }

  return out.join('\n');
}

function beginsNonTableBlock(line) {
  return /^\s{0,3}(#{1,6}\s+|>|```|~~~|[-+*]\s+|\d+[.)]\s+)/.test(line) ||
    /^\s{0,3}((\*\s*){3,}|(-\s*){3,}|(_\s*){3,})\s*$/.test(line);
}

function renderInline(value = '') {
  const htmlTokens = [];
  const token = (html) => {
    const placeholder = `\u0000HTML${htmlTokens.length}\u0000`;
    htmlTokens.push(html);
    return placeholder;
  };

  let text = String(value);

  text = text.replace(/`([^`\n]+)`/g, (_, code) =>
    token(`<code>${escapeHtml(code)}</code>`)
  );

  text = text.replace(/!\[([^\]]*)\]\(([^)\s]+)(?:\s+"([^"]*)")?\)/g, (whole, alt, src, title) => {
    const safe = safeHref(src);
    if (!safe) return whole;
    const titleAttr = title ? ` title="${escapeAttr(title)}"` : '';
    return token(`<img src="${escapeAttr(safe)}" alt="${escapeAttr(alt)}"${titleAttr} loading="lazy">`);
  });

  text = text.replace(/\[([^\]]+)\]\(([^)\s]+)(?:\s+"([^"]*)")?\)/g, (whole, label, href, title) => {
    const safe = safeHref(href);
    if (!safe) return whole;
    const titleAttr = title ? ` title="${escapeAttr(title)}"` : '';
    return token(`<a href="${escapeAttr(safe)}"${titleAttr} target="_blank" rel="noopener noreferrer">${renderInline(label)}</a>`);
  });

  text = text.replace(/(^|[\s(])((?:https?:\/\/)[^\s<]+[^<.,:;"')\]\s])/g, (_, prefix, href) =>
    `${prefix}${token(`<a href="${escapeAttr(href)}" target="_blank" rel="noopener noreferrer">${escapeHtml(href)}</a>`)}`
  );

  text = escapeHtml(text);

  text = text
    .replace(/\*\*([^*\n]+)\*\*/g, '<strong>$1</strong>')
    .replace(/__([^_\n]+)__/g, '<strong>$1</strong>')
    .replace(/~~([^~\n]+)~~/g, '<del>$1</del>')
    .replace(/(^|[^\w])\*([^*\n]+)\*(?!\*)/g, '$1<em>$2</em>')
    .replace(/(^|[^\w])_([^_\n]+)_(?!\w)/g, '$1<em>$2</em>');

  text = text.replace(/ {2}\n/g, '<br>').replace(/\n/g, ' ');
  text = text.replace(/\u0000HTML(\d+)\u0000/g, (_, index) => htmlTokens[Number(index)] ?? '');
  return text;
}
function splitTableRow(line) {
  let text = String(line).trim();
  if (text.startsWith('|')) text = text.slice(1);
  if (text.endsWith('|')) text = text.slice(0, -1);

  const cells = [];
  let current = '';
  let escaped = false;
  for (const char of text) {
    if (escaped) {
      current += char;
      escaped = false;
      continue;
    }
    if (char === '\\') {
      escaped = true;
      current += char;
      continue;
    }
    if (char === '|') {
      cells.push(current.replace(/\\\|/g, '|'));
      current = '';
      continue;
    }
    current += char;
  }
  cells.push(current.replace(/\\\|/g, '|'));
  return cells;
}

function tableAlignment(cell) {
  const value = String(cell).trim();
  if (value.startsWith(':') && value.endsWith(':')) return 'center';
  if (value.endsWith(':')) return 'right';
  if (value.startsWith(':')) return 'left';
  return '';
}

function alignmentAttr(alignment) {
  return alignment ? ` style="text-align:${alignment}"` : '';
}

function safeHref(value) {
  const href = String(value ?? '').trim();
  if (!href) return '';
  if (/^(https?:|mailto:)/i.test(href)) return href;
  if (/^(\/|#|\.\.?\/)/.test(href)) return href;
  return '';
}

function decodeHtmlEntities(value) {
  return String(value)
    .replace(/&amp;/g, '&')
    .replace(/&quot;/g, '"')
    .replace(/&#39;/g, "'");
}

function escapeHtml(value = '') {
  return String(value).replace(/[&<>"']/g, (char) => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  }[char]));
}

function escapeAttr(value = '') {
  return escapeHtml(value);
}

function escapeRegExp(value = '') {
  return String(value).replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}
