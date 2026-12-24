#!/usr/bin/env python3
"""Writes FibAlgo's scripts in Chinese, and their English back for OpenBar's English UI.

FibAlgo's indicators (https://github.com/FibAlgo/free-tradingview-indicators, MPL-2.0) are kept in
work/indicators/fibalgo_*.pine with their algorithm as upstream has it. Their words are Chinese
there, and lang/en_fibalgo.go has the English of each. zh_CN.json is the one table that says which
Chinese string each English string of upstream becomes, by script, so a new upstream version can be
ported by applying its diff to the script and running this again: only strings the table does not
know are reported.

    python3 tools/fibalgo/translate.py            # translate the scripts in place, report what is left
    python3 tools/fibalgo/translate.py --check    # fail if a script has an English string the table lacks
    python3 tools/fibalgo/translate.py --en       # write work/lang/en_fibalgo.go from the table

Only string literals are rewritten; comments stay as upstream wrote them. A literal that is not a
word for the reader (a number format, a timeframe, a letter of a swing, a state the code compares)
is left alone when KEEP matches it, so the code's own comparisons keep working.
"""
import json
import os
import re
import subprocess
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.abspath(os.path.join(HERE, "..", ".."))
INDICATORS = os.path.join(ROOT, "work", "indicators")
TABLE = os.path.join(HERE, "zh_CN.json")
EN_FILE = os.path.join(ROOT, "work", "lang", "en_fibalgo.go")

# A Pine string literal, '...' or "...", with backslash escapes.
LITERAL = re.compile(r"'(?:\\.|[^'\\\n])*'|\"(?:\\.|[^\"\\\n])*\"")

# What a literal may be and still be left as it is: not shown, or shown as it is on TradingView.
KEEP = [
    r"^[\d.,#%:\-+ ]*$",            # number and date formats
    r"^ \\n( \\n)* ?$", r"^\\n$", r"^[Bb]\\n$", r"^yyyy-MM-dd$",              # spacers of blank lines
    r"^\\n\\n$", r"^ ATR$", r"^ \(n=$", r"^[1-3]R$",
    r"^([BbCc]\??|B\??|\\n[bcB])$",  # letters of a swing, with a question mark while unconfirmed
    r"^[A-Z?]$", r"^9T $", r"^AB=CD( x)?$", r"^AB=CD - $", r"^[xyz]\d?$", r"^BC$",
    r"^SC$", r"^BC$",                # not reached, kept for clarity
    r"^(PDH|PDL|PWH|PWL)( \(.*\))?$", r"^(PD|PW)$",
    r"^[DW]$", r"^[0-9]+[DWM]?$", r"^(forex|crypto)$",
    r"^(UTC|GMT)[+-]\d+(:\d\d)?$", r"^[A-Z][a-z]+/[A-Za-z_]+$",
    r"^n$", r"^\(n=$", r"^ \+ BC $", r"^C $", r"^: BC $", r"^ \+ $", r"^ - $", r"^/$",
]
KEEP = [re.compile(p) for p in KEEP]


def unquote(lit):
    return lit[1:-1].replace("\\'", "'").replace('\\"', '"')


def quote(text):
    for q in ("'", '"'):
        if q not in text:
            return q + text + q
    return '"' + text.replace('"', '\\"') + '"'


def translate(src, table):
    left = {}
    done = set(table.values())  # what an earlier run wrote

    def swap(m):
        lit = m.group(0)
        value = unquote(lit)
        if has_han(value):  # already Chinese, from an earlier run
            return lit
        if value in table or value in done:
            return quote(table.get(value, value))
        if not re.search(r"[A-Za-z]", value) or any(k.match(value) for k in KEEP):
            return lit
        left[value] = left.get(value, 0) + 1
        return lit

    # Comments are skipped: each is cut out and put back as it was.
    comments = []

    def hold(m):
        comments.append(m.group(0))
        return "\x00%d\x00" % (len(comments) - 1)

    src = re.sub(r"//[^\n]*", hold, src)
    src = LITERAL.sub(swap, src)
    src = re.sub(r"\x00(\d+)\x00", lambda m: comments[int(m.group(1))], src)
    return src, left


def has_han(s):
    return any("\u4e00" <= ch <= "\u9fff" for ch in s)


# Chinese that another of OpenBar's files already gives its English, and that these scripts use
# in the same sense: theirs is read.
NOT_EN_OURS = {"数据不足", "已失效", "进行中"}

# The English of the words the Pine engine's own additions say (pine/compat_builtins.go).
ENGINE = {
    "time 的 bars_back 要是数字，周期要是文字，如 \"D\"": "time's bars_back must be a number and its timeframe text, as \"D\"",
    "这个 str 函数要两段文字": "this str function takes two strings",
    "str.replace_all 要三段文字": "str.replace_all takes three strings",
    "str.substring 要一段文字和开始位置": "str.substring takes a string and a start position",
    "str.repeat 要一段文字和次数": "str.repeat takes a string and a count",
}

SHORT_UI = {
    "区间": "Range",
    "计数": "Count",
    "绘制": "Drawing",
    "事件": "Event",
    "极小": "Tiny",
    "核心": "Core",
    "投影": "Projection",
    "摆动": "Swing",
    "简表": "Strip",
    "面板": "Panel",
    "评分": "Score",
    "扩展": "Extended",
    "小": "Small",
    "大": "Large",
    "无": "None",
    "右上": "Top right",
    "右下": "Bottom right",
    "左上": "Top left",
    "左下": "Bottom left",
}


def go_literal(s):
    return '"' + s.replace("\\", "\\\\").replace('"', '\\"') + '"'


def main():
    mode = sys.argv[1] if len(sys.argv) > 1 else ""
    table = json.load(open(TABLE, encoding="utf-8"))
    failed = False
    for name, strings in sorted(table.items()):
        path = os.path.join(INDICATORS, name)
        with open(path, encoding="utf-8") as f:
            src = f.read()
        out, left = translate(src, strings)
        if left:
            failed = True
            print("%s: %d English strings the table lacks:" % (name, len(left)))
            for value in sorted(left):
                print("   %r" % value)
        if mode != "--check" and out != src:
            with open(path, "w", encoding="utf-8") as f:
                f.write(out)
            print("%s: translated" % name)
    if mode == "--en":
        lines = ["package lang", "", "// The English of the FibAlgo scripts' Chinese, from tools/fibalgo/zh_CN.json.",
                 "// Run tools/fibalgo/translate.py --en after changing that table.", "",
                 'func init() {', "\tfor zh, enText := range map[string]string{"]
        n = 0
        seen = set()
        for name, strings in sorted(table.items()):
            for en, zh in sorted(strings.items()):
                # A phrase a script assembles from parts, or one or two bare characters, is no
                # key: it is only ever read inside a longer string.
                if not has_han(zh) or len(zh.strip()) < 3 or zh != zh.strip() or en != en.strip():
                    continue
                if zh in NOT_EN_OURS:
                    continue
                if zh in seen:
                    continue
                seen.add(zh)
                lines.append("\t\t%s: %s," % (go_literal(zh), go_literal(en)))
                n += 1
        for zh, en in sorted(SHORT_UI.items()):
            lines.append("\t\t%s: %s," % (go_literal(zh), go_literal(en)))
        for zh, en in sorted(ENGINE.items()):
            lines.append("\t\t%s: %s," % (go_literal(zh), go_literal(en)))
        lines += ["\t} {", "\t\ten[zh] = enText", "\t}", "}", ""]
        with open(EN_FILE, "w", encoding="utf-8") as f:
            f.write("\n".join(lines))
        subprocess.run(["gofmt", "-w", EN_FILE], check=True)
        print("%s: %d English strings" % (os.path.relpath(EN_FILE, ROOT), n))
    if mode == "--check" and failed:
        sys.exit(1)


if __name__ == "__main__":
    main()
