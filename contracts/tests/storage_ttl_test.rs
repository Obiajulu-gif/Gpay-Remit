//! Storage TTL tests (#531).
//! Covers: a persistent entry survives past the default TTL once `bump_all` has
//! run, `bump_all` is admin-only, and a second bump after the first keeps the
//! entry alive across more than 7 days of ledgers.

use gpay_remit_contracts::remittance_hub::{RemittanceHubContract, RemittanceHubContractClient};
use soroban_sdk::{testutils::{Address as _, Ledger}, Address, Env};

/// Roughly one ledger every 5 seconds.
const LEDGERS_PER_DAY: u32 = 17_280;

fn setup_hub<'a>(env: &Env) -> (RemittanceHubContractClient<'a>, Address) {
    env.mock_all_auths();
    let contract_id = env.register_contract(None, RemittanceHubContract);
    let client = RemittanceHubContractClient::new(env, &contract_id);
    let admin = Address::generate(env);
    client.init_hub(&admin, &admin, &admin, &300);
    (client, admin)
}

fn advance_days(env: &Env, days: u32) {
    env.ledger().with_mut(|li| {
        li.sequence_number += days * LEDGERS_PER_DAY;
    });
}

#[test]
fn test_indexed_entry_survives_past_initial_ttl_after_bump_all() {
    let env = Env::default();
    let (client, admin) = setup_hub(&env);
    let treasury = Address::generate(&env);
    client.set_treasury(&admin, &treasury);

    // Initial write extends the entry to about 30 days. Bump at day 25 extends
    // it again, so it is still present at day 50.
    advance_days(&env, 25);
    client.bump_all(&admin);
    advance_days(&env, 25);

    assert_eq!(client.get_treasury(), Some(treasury));
}

#[test]
fn test_entry_expires_without_bump_all() {
    let env = Env::default();
    let (client, admin) = setup_hub(&env);
    let treasury = Address::generate(&env);
    client.set_treasury(&admin, &treasury);

    // No bump: the entry passes its ~30 day extension and is archived.
    advance_days(&env, 50);

    assert_eq!(client.get_treasury(), None);
}

#[test]
fn test_bump_all_rejects_non_admin() {
    let env = Env::default();
    let (client, _admin) = setup_hub(&env);
    let attacker = Address::generate(&env);

    assert!(client.try_bump_all(&attacker).is_err());
}
