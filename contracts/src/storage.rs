use soroban_sdk::{contracttype, symbol_short, Env, IntoVal, Symbol, Val, Vec};

const DEFAULT_STORAGE_THRESHOLD: u32 = 100_000;

#[derive(Clone, Copy)]
#[contracttype]
pub enum StorageKey {
    EntryCount,
    Threshold,
}

/// Increment or decrement the contract's tracked storage entry count.
pub fn track_storage_entry(env: &Env, added: bool) {
    let mut count: u32 = env
        .storage()
        .instance()
        .get(&StorageKey::EntryCount)
        .unwrap_or(0);
    count = if added {
        count.saturating_add(1)
    } else {
        count.saturating_sub(1)
    };
    env.storage()
        .instance()
        .set(&StorageKey::EntryCount, &count);

    let threshold: u32 = env
        .storage()
        .instance()
        .get(&StorageKey::Threshold)
        .unwrap_or(DEFAULT_STORAGE_THRESHOLD);
    if count > threshold {
        env.events().publish(
            (symbol_short!("storage"), symbol_short!("alert")),
            (count, threshold),
        );
    }
}

/// Set the storage entry threshold that emits an alert event.
pub fn set_storage_threshold(env: &Env, threshold: u32) {
    env.storage()
        .instance()
        .set(&StorageKey::Threshold, &threshold);
}

/// View the total number of tracked persistent and instance storage entries.
pub fn get_storage_size(env: &Env) -> u32 {
    env.storage()
        .instance()
        .get(&StorageKey::EntryCount)
        .unwrap_or(0)
}

pub fn storage_event_payload(env: &Env) -> (u32, u32) {
    let count = get_storage_size(env);
    let threshold = env
        .storage()
        .instance()
        .get(&StorageKey::Threshold)
        .unwrap_or(DEFAULT_STORAGE_THRESHOLD);
    (count, threshold)
}

pub fn storage_alert_name() -> Symbol {
    symbol_short!("storage")
}

/// Ledgers before expiry at which a persistent entry is extended (about 7 days at 5s per ledger).
pub const PERSISTENT_TTL_THRESHOLD: u32 = 120_960;
/// Ledgers an entry is extended to on each write (about 30 days).
pub const PERSISTENT_TTL_EXTEND_TO: u32 = 518_400;

/// Write a persistent entry and extend its TTL, so data written through this
/// path does not expire after the default ~7 days.
pub fn set_persistent<K, V>(env: &Env, key: &K, value: &V)
where
    K: IntoVal<Env, Val>,
    V: IntoVal<Env, Val>,
{
    env.storage().persistent().set(key, value);
    env.storage()
        .persistent()
        .extend_ttl(key, PERSISTENT_TTL_THRESHOLD, PERSISTENT_TTL_EXTEND_TO);
}

/// Subsystem index names. Each persistent write made through
/// `set_persistent_indexed` records its key under one of these, so `bump_all`
/// can extend every indexed entry without listing storage.
pub fn subsystems() -> [Symbol; 5] {
    [
        symbol_short!("hub"),
        symbol_short!("kyc"),
        symbol_short!("aml"),
        symbol_short!("escrow"),
        symbol_short!("pause"),
    ]
}

/// Like `set_persistent`, but also records the key in the subsystem's index so
/// `bump_all` can extend it later. Keys written before indexing was added are
/// not in the index and are not covered by `bump_all`.
pub fn set_persistent_indexed<K, V>(env: &Env, subsystem: Symbol, key: &K, value: &V)
where
    K: IntoVal<Env, Val> + Clone,
    V: IntoVal<Env, Val>,
{
    set_persistent(env, key, value);

    let key_val: Val = key.clone().into_val(env);
    let mut index: Vec<Val> = env
        .storage()
        .persistent()
        .get(&subsystem)
        .unwrap_or_else(|| Vec::new(env));
    if !index.contains(&key_val) {
        index.push_back(key_val);
        env.storage().persistent().set(&subsystem, &index);
    }
    env.storage().persistent().extend_ttl(
        &subsystem,
        PERSISTENT_TTL_THRESHOLD,
        PERSISTENT_TTL_EXTEND_TO,
    );
}

/// Extend the TTL of every indexed entry in every subsystem, and of the indexes
/// themselves. Entries that no longer exist are skipped.
pub fn bump_all(env: &Env) {
    for subsystem in subsystems().iter() {
        let Some(index) = env
            .storage()
            .persistent()
            .get::<Symbol, Vec<Val>>(subsystem)
        else {
            continue;
        };
        for key in index.iter() {
            if env.storage().persistent().has(&key) {
                env.storage().persistent().extend_ttl(
                    &key,
                    PERSISTENT_TTL_THRESHOLD,
                    PERSISTENT_TTL_EXTEND_TO,
                );
            }
        }
        env.storage().persistent().extend_ttl(
            subsystem,
            PERSISTENT_TTL_THRESHOLD,
            PERSISTENT_TTL_EXTEND_TO,
        );
    }
}
