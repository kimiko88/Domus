# Wireless M-Bus & OMS Smart Metering (WASI)

> **EXPERIMENTAL — not executable:** this is a source-only prototype. No `plugin.wasm` artifact is shipped and Domus has no WASM execution runtime, so it cannot run, classify, control, or protect anything. Do not rely on it for safety.

Plugin WASI ad alte prestazioni per la ricezione e decodifica di telegrammi OMS su frequenza 868 MHz da contatori di calore, acqua e gas.

## Caratteristiche
- **Isolamento di Memoria**: Decodifica frame radio crittografati AES-128 senza rischi di buffer overrun.
- **Supporto OMS v3 / v4**: Supporto per contatori Diehl Hydrus, Kamstrup Multical, B-Meters e Sontex.
- **Licenza**: Apache-2.0 Open Source.
