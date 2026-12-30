type Field = string | number | null | undefined

function csvField(value: Field): string {
  if (value == null) return ''
  if (typeof value === 'number') return String(value)
  // A spreadsheet may interpret user-entered text as a formula even when
  // the field is CSV-quoted. Protect leading whitespace and control chars.
  const text = /^(?:[\t\r\n]|\s*[=+\-@＝＋－＠])/.test(value) ? "'" + value : value
  return /[",\r\n]/.test(text) ? '"' + text.replaceAll('"','""') + '"' : text
}

export function encodeCsv(rows: Field[][]): string {
  return '\uFEFF' + rows.map(row => row.map(csvField).join(',')).join('\r\n') + '\r\n'
}

export function downloadCsv(filename: string, rows: Field[][]) {
  const blob = new Blob([encodeCsv(rows)], {type: 'text/csv;charset=utf-8'})
  const link = document.createElement('a')
  const url = URL.createObjectURL(blob)
  link.href = url
  link.download = filename
  link.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 2000)
}
