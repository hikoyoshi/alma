#!/usr/bin/env node
/**
 * Local personal office document helper (DOCX / XLSX / PDF / TXT / MD).
 * Uses Alma's pre-installed mammoth, xlsx, and pdfjs-dist packages when available.
 */
import fs from 'node:fs';
import path from 'node:path';

function parseArgs(argv) {
  const pos = [];
  const flags = {};
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a.startsWith('--')) {
      const k = a.slice(2);
      const next = argv[i + 1];
      if (next !== undefined && !next.startsWith('--')) {
        flags[k] = next;
        i++;
      } else {
        flags[k] = 'true';
      }
    } else {
      pos.push(a);
    }
  }
  return { pos, flags };
}

async function readDoc(filePath) {
  const abs = path.resolve(filePath);
  const ext = path.extname(abs).toLowerCase();
  if (ext === '.docx') {
    const mammoth = await import('mammoth');
    const res = await mammoth.extractRawText({ path: abs });
    return { format: 'docx', path: abs, text: res.value };
  }
  if (ext === '.xlsx' || ext === '.xls' || ext === '.csv') {
    const XLSX = await import('xlsx');
    const wb = XLSX.readFile(abs);
    const sheets = {};
    for (const name of wb.SheetNames) {
      sheets[name] = XLSX.utils.sheet_to_json(wb.Sheets[name], { header: 1 });
    }
    return { format: ext.slice(1), path: abs, sheetNames: wb.SheetNames, sheets };
  }
  if (ext === '.pdf') {
    const pdfjs = await import('pdfjs-dist/legacy/build/pdf.mjs');
    const data = new Uint8Array(fs.readFileSync(abs));
    const doc = await pdfjs.getDocument({ data }).promise;
    const pages = [];
    for (let i = 1; i <= doc.numPages; i++) {
      const page = await doc.getPage(i);
      const content = await page.getTextContent();
      pages.push(content.items.map((it) => it.str || '').join(' '));
    }
    return { format: 'pdf', path: abs, numPages: doc.numPages, text: pages.join('\n\n') };
  }
  return { format: ext.slice(1) || 'text', path: abs, text: fs.readFileSync(abs, 'utf8') };
}

async function writeXlsx(outPath, sheetName, rows) {
  const XLSX = await import('xlsx');
  const wb = XLSX.utils.book_new();
  const ws = XLSX.utils.aoa_to_sheet(rows);
  XLSX.utils.book_append_sheet(wb, ws, sheetName || 'Sheet1');
  const abs = path.resolve(outPath);
  fs.mkdirSync(path.dirname(abs), { recursive: true });
  XLSX.writeFile(wb, abs);
  return { ok: true, out: abs, rows: rows.length };
}

async function main() {
  const { pos, flags } = parseArgs(process.argv.slice(2));
  const [cmd, file] = pos;
  if (cmd === 'read' && file) {
    console.log(JSON.stringify(await readDoc(file), null, 2));
    return;
  }
  if (cmd === 'write-xlsx' && file) {
    const rows = JSON.parse(flags.json || '[]');
    console.log(JSON.stringify(await writeXlsx(file, flags.sheet || 'Sheet1', rows), null, 2));
    return;
  }
  console.log('Usage:\n  node doc-tools.mjs read <file.docx|xlsx|pdf|md>\n  node doc-tools.mjs write-xlsx <out.xlsx> --sheet "Sheet1" --json \'[["A","B"]]\'');
}

main().catch((err) => {
  console.error(err.message || String(err));
  process.exit(1);
});
