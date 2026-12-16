#! /usr/bin/env python3

"""
Render benchmark results as SVG bar charts.

Reads the hyperfine markdown tables in this directory, builds an ECharts
config for each of them and downloads the rendered SVG from x-cmd draw
(https://github.com/x-cmd/draw). The charts are stored next to the tables,
e.g. bench-cold.md -> bench-cold.svg.

Run it from anywhere after sort.py:

    ./charts.py
"""

import json
import os
import re
import sys
import urllib.parse
import urllib.request

DRAW_URL = 'https://www.x-cmd.com/draw/echarts'

DIR = os.path.dirname(os.path.abspath(__file__))

CHARTS = {
    'bench-cold.md': 'Cold cache',
    'bench-warm.md': 'Warm cache',
}

WIDTH = 1280
GRID_LEFT = 292
GRID_TOP = 118
GRID_BOTTOM = 76
ROW_HEIGHT = 46

BACKGROUND = '#FAF8F4'
TEXT = '#262626'
MUTED = '#6F6A63'
AXIS = '#D8D1C6'
SPLIT = '#EAE4DA'

GDU = '#4F8A86'
GDU_DB = '#D9814C'
OTHER = '#B9B2A6'

LEGEND = [
    (GDU, 'gdu'),
    (GDU_DB, 'gdu --db (persistent cache)'),
    (OTHER, 'Other tools'),
]


def parse(path):
    """Return (unit, [(command, mean)]) from a hyperfine markdown table."""
    with open(path) as fp:
        lines = [line for line in fp if line.startswith('|')]

    unit = re.search(r'\[(\w+)\]', lines[0]).group(1)

    rows = []
    for line in lines[2:]:
        parts = [part.strip() for part in line.split('|')]
        command = parts[1].strip('`')
        command = re.sub(r' [~/]$', '', command)
        mean = float(parts[2].split('±')[0])
        rows.append((command, mean))

    return unit, rows


def color(command):
    if 'gdu' not in command.split():
        return OTHER
    if '--db' in command:
        return GDU_DB
    return GDU


def legend(colors):
    graphic = []
    x = GRID_LEFT
    for fill, text in LEGEND:
        if fill not in colors:
            continue
        graphic.append({
            'type': 'rect', 'x': x, 'y': 78,
            'shape': {'width': 14, 'height': 14, 'r': 2},
            'style': {'fill': fill},
        })
        graphic.append({
            'type': 'text', 'x': x + 21, 'y': 78,
            'style': {'text': text, 'fill': MUTED, 'fontSize': 17},
        })
        # rough width of the text plus gap to the next item
        x += 21 + round(len(text) * 17 * 0.45) + 30
    return graphic


def option(title, unit, rows):
    # slowest first, so the fastest tool ends up at the top
    rows = sorted(rows, key=lambda row: row[1], reverse=True)
    decimals = 2 if unit == 's' else 1
    axis_style = {'lineStyle': {'color': AXIS}}

    return {
        'backgroundColor': BACKGROUND,
        'title': {
            'text': f'{title} — Mean Wall Time per tool',
            'left': 'center', 'top': 10,
            'textStyle': {'fontSize': 30, 'color': TEXT},
        },
        'grid': {'left': GRID_LEFT, 'right': 95, 'top': GRID_TOP,
                 'bottom': GRID_BOTTOM},
        'xAxis': {
            'type': 'value',
            'name': f'Mean Wall Time ({unit})',
            'nameLocation': 'middle', 'nameGap': 46,
            'nameTextStyle': {'color': MUTED, 'fontSize': 18},
            'axisLabel': {'color': MUTED, 'fontSize': 18},
            'axisLine': axis_style,
            'axisTick': axis_style,
            'splitLine': {'lineStyle': {'color': SPLIT}},
        },
        'yAxis': {
            'type': 'category',
            'data': [command for command, _ in rows],
            'axisLabel': {'color': TEXT, 'fontSize': 18},
            'axisLine': axis_style,
            'axisTick': {'show': False},
        },
        'graphic': legend({color(command) for command, _ in rows}),
        'series': [{
            'type': 'bar', 'barWidth': 22, 'clip': False,
            'itemStyle': {'borderRadius': [0, 5, 5, 0]},
            'label': {'show': True, 'position': 'right', 'distance': 10,
                      'color': TEXT, 'fontSize': 16, 'fontWeight': 'bold'},
            'data': [{
                'value': mean,
                'itemStyle': {'color': color(command)},
                'label': {'formatter': f'{mean:.{decimals}f} {unit}'},
            } for command, mean in rows],
        }],
    }


def download(opt, height, path):
    data = json.dumps(opt, ensure_ascii=False, separators=(',', ':'))
    query = urllib.parse.urlencode({'w': WIDTH, 'h': height, 'd': data},
                                   quote_via=urllib.parse.quote)
    req = urllib.request.Request(f'{DRAW_URL}?{query}',
                                 headers={'User-Agent': 'gdu-benchmarks'})
    with urllib.request.urlopen(req, timeout=60) as resp:
        content_type = resp.headers.get('Content-Type', '')
        body = resp.read()

    if not content_type.startswith('image/svg+xml'):
        raise RuntimeError(f'unexpected content type: {content_type}')

    with open(path, 'wb') as fp:
        fp.write(body)


def main():
    for name, title in CHARTS.items():
        unit, rows = parse(os.path.join(DIR, name))
        height = GRID_TOP + GRID_BOTTOM + ROW_HEIGHT * len(rows)
        svg = os.path.join(DIR, name[:-len('.md')] + '.svg')
        download(option(title, unit, rows), height, svg)
        print(f'{svg}', file=sys.stderr)

    print('ok')


if __name__ == '__main__':
    main()
