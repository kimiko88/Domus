# Local Acoustic Event & Emergency Siren Classifier (WASI)

> **EXPERIMENTAL — not executable:** this is a source-only prototype. No `plugin.wasm` artifact is shipped and Domus has no WASM execution runtime, so it cannot run, classify, control, or protect anything. Do not rely on it for safety.

Classificazione acustica edge con modelli quantizzati (WASI-NN) per il riconoscimento immediato di sirene salvavita (T3 fumo, T4 monossido), rottura vetri e pianto bambini.

- **Privacy Totale**: Il flusso audio non viene mai registrato su disco né inviato a server cloud.
- **Latenza**: Inferenza locale in <15 ms.
- **Licenza**: Apache-2.0 Open Source.
