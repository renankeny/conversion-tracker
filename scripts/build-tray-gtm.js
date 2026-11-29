const fs = require('fs');
const path = require('path');
const { execSync } = require('child_process');

const GTM_HARD_LIMIT = 20000;
const GTM_TEMPLATE_SAFE_LIMIT = 19200;

const inputPath = path.join(__dirname, '../backend/internal/handlers/assets/tray-tracker.js.tmpl');
const outputPath = path.join(__dirname, '../backend/internal/handlers/assets/tray-tracker-gtm.js.tmpl');
const tmpPath = path.join(__dirname, '.tmp-tray.js');
const tmpMinPath = path.join(__dirname, '.tmp-tray-min.js');

let content = fs.readFileSync(inputPath, 'utf8');

// Substitui tags Go (incluindo blocos if/else de arrays) por placeholders válidos em JS.
const replacements = [
  { re: /{{\s*\.TrayConfigJSON\s*}}/g, orig: '{{.TrayConfigJSON}}', tmp: '"__TMPL_TrayConfigJSON__"' },
  { re: /{{\s*\.PixelNameJSON\s*}}/g, orig: '{{.PixelNameJSON}}', tmp: '"__TMPL_PixelNameJSON__"' },
  { re: /{{\s*\.MetaPixelIDsJSON\s*}}/g, orig: '{{.MetaPixelIDsJSON}}', tmp: '"__TMPL_MetaPixelIDsJSON__"' },
  { re: /{{\s*\.TiktokPixelIDsJSON\s*}}/g, orig: '{{.TiktokPixelIDsJSON}}', tmp: '"__TMPL_TiktokPixelIDsJSON__"' },
  { re: /{{\s*\.GA4MeasurementIDJSON\s*}}/g, orig: '{{.GA4MeasurementIDJSON}}', tmp: '"__TMPL_GA4MeasurementIDJSON__"' },
  { re: /{{\s*\.APIURLJSON\s*}}/g, orig: '{{.APIURLJSON}}', tmp: '"__TMPL_APIURLJSON__"' },
];

for (const r of replacements) {
  content = content.replaceAll(r.re, r.tmp);
}

fs.writeFileSync(tmpPath, content);

const localEsbuild = path.join(__dirname, '../frontend/node_modules/.bin/esbuild');
const esbuildCmd = fs.existsSync(localEsbuild) ? `"${localEsbuild}"` : 'npx esbuild';

try {
  execSync(`${esbuildCmd} "${tmpPath}" --minify --target=es5 --supported:template-literal=false --drop:console --outfile="${tmpMinPath}"`, {
    stdio: 'inherit',
  });
} finally {
  try { fs.unlinkSync(tmpPath); } catch (_) {}
}

let minified = fs.readFileSync(tmpMinPath, 'utf8').trim();
try { fs.unlinkSync(tmpMinPath); } catch (_) {}

minified = minified
  .replace(/,window\.console;/g, ';')
  .replace(/,window\.console,/g, ',')
  .replace(/window\.console;/g, '');

for (const r of replacements) {
  minified = minified.replaceAll(r.tmp, r.orig);
}

const remaining = minified.match(/__TMPL_[A-Za-z0-9_]+__/g);
if (remaining && remaining.length > 0) {
  console.error('[ERRO] Placeholders não restaurados:', remaining);
  process.exit(1);
}

const finalContent = `function() {\n${minified}\n  return true;\n}`;
const totalChars = finalContent.length;

if (totalChars > GTM_TEMPLATE_SAFE_LIMIT) {
  console.error(`[ERRO CRÍTICO GTM] Template com ${totalChars} caracteres ultrapassa o limite seguro de ${GTM_TEMPLATE_SAFE_LIMIT} (teto GTM: ${GTM_HARD_LIMIT}).`);
  process.exit(1);
}

fs.writeFileSync(outputPath, finalContent);
console.log(`✔ Gerado: ${outputPath}`);
console.log(`✔ Tamanho template: ${totalChars} chars (limite seguro: ${GTM_TEMPLATE_SAFE_LIMIT} | teto GTM: ${GTM_HARD_LIMIT} | folga: ${GTM_HARD_LIMIT - totalChars} chars)`);
