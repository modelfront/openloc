"""Writes internal/wordseg/rust/lists/zh-supplement.tsv: Chinese words that
ICU's CJ dictionary lacks, with costs on its scale.

    python3 make.py <cjdict.tsv> <jieba dict.txt>

<cjdict.tsv> is ICU's dictionary as `word<TAB>cost` lines:
    cd ../rust && cargo run --example cjdict --target <this machine's target>
<jieba dict.txt> is jieba's dictionary (`word freq tag` lines), as the jieba-rs
crate ships it in src/data/dict.txt.

The list: jieba words of two or more Han characters that ICU's dictionary
lacks, except those that split wholly into ICU words of two or more characters
(compounds of free words such as 机器翻译 stay runs of words), the LIMIT most
frequent in jieba, sorted by UTF-8 bytes. A word's cost comes from a least-
squares fit of ICU's cost on ln(jieba probability) over the words both
dictionaries hold, clamped to ICU's own range.
"""

import math
import sys

LIMIT = 100_000
OUT = "../rust/lists/zh-supplement.tsv"


def is_han(word):
    return all(
        0x3400 <= ord(c) <= 0x9FFF or 0xF900 <= ord(c) <= 0xFAFF or 0x20000 <= ord(c) <= 0x323AF
        for c in word
    )


def main(icu_path, jieba_path):
    icu = {}
    with open(icu_path, encoding="utf-8") as f:
        for line in f:
            word, cost = line.rstrip("\n").split("\t")
            icu[word] = int(cost)
    jieba = {}
    with open(jieba_path, encoding="utf-8") as f:
        for line in f:
            parts = line.split()
            if len(parts) >= 2 and parts[0] not in jieba:
                jieba[parts[0]] = int(parts[1])
    total = sum(jieba.values())

    shared = [(math.log(jieba[w] / total), icu[w]) for w in jieba if w in icu and len(w) >= 2 and is_han(w)]
    mean_x = sum(x for x, _ in shared) / len(shared)
    mean_y = sum(y for _, y in shared) / len(shared)
    slope = sum((x - mean_x) * (y - mean_y) for x, y in shared) / sum((x - mean_x) ** 2 for x, _ in shared)
    intercept = mean_y - slope * mean_x
    low, high = min(icu.values()), max(icu.values())

    def cost(freq):
        return max(low, min(high, round(intercept + slope * math.log(freq / total))))

    def free_compound(word):
        whole = [True] + [False] * len(word)
        for i in range(len(word)):
            if whole[i]:
                for j in range(i + 2, len(word) + 1):
                    if word[i:j] in icu:
                        whole[j] = True
        return whole[len(word)]

    words = sorted(
        ((f, w) for w, f in jieba.items() if len(w) >= 2 and is_han(w) and w not in icu and not free_compound(w)),
        key=lambda t: (-t[0], t[1]),
    )[:LIMIT]
    with open(OUT, "w", encoding="utf-8", newline="\n") as out:
        for f, w in sorted(words, key=lambda t: t[1].encode()):
            out.write(f"{w}\t{cost(f)}\n")
    print(f"cost = {intercept:.2f} + {slope:.3f} ln p over {len(shared)} shared words; wrote {len(words)} words to {OUT}")


if __name__ == "__main__":
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    main(sys.argv[1], sys.argv[2])
