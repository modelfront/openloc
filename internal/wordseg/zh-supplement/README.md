# Chinese supplement word list

`make.py` writes `../rust/lists/zh-supplement.tsv`, the Chinese words that ICU's
CJ dictionary lacks, with costs on its scale; `wordseg.wasm` counts them as
dictionary words in the lowest-cost split. The source is jieba's dictionary as
the jieba-rs crate ships it (`src/data/dict.txt`), MIT-licensed: `LICENSE-jieba`
and `LICENSE-jieba-rs` are the license files of the two source repositories (the
crate itself ships none), and `SOURCE` names the data and its version for the
notices (`../crates.sh`).

To rebuild the list:

```bash
cargo fetch --manifest-path <a crate that depends on jieba-rs = "=0.11.0">
(cd ../rust && cargo run --example cjdict --target <this machine's target>) > /tmp/cjdict.tsv
python3 make.py /tmp/cjdict.tsv ~/.cargo/registry/src/*/jieba-rs-0.11.0/src/data/dict.txt
```

then `make -C ..` and commit the list, the wasm and `../licenses/`.
