# Spec Delta

## Purpose

Defines the observable behavior of the topup USD multiplier: a configurable multiplier applied to the quota credited when a user completes a topup, while the paid amount and order record remain in USD.

## ADDED Requirements

### Requirement: Multiplier applies to all topup channels
The system SHALL apply the configured topup USD multiplier to the quota credited for every topup channel (Stripe, epay/Waffo/Pancake, Creem, and admin manual completion).

#### Scenario: New topup credits multiplied quota
- **GIVEN** topup USD multiplier is configured as 7
- **WHEN** a user completes a topup order paying 10 USD
- **THEN** the user's quota increases by 10 USD worth of quota multiplied by 7 (i.e. equivalent to 70 USD of quota)

#### Scenario: Topup order record stays in USD
- **GIVEN** topup USD multiplier is configured as 7
- **WHEN** a user completes a topup order paying 10 USD
- **THEN** the topup order's amount/money fields remain recorded as 10 USD and are not multiplied

### Requirement: Multiplier default and scope
The system SHALL treat the topup USD multiplier as 1 when not configured, and SHALL apply it only to newly completed topup orders, without retroactively changing historical topup records.

#### Scenario: Default multiplier preserves existing behavior
- **GIVEN** topup USD multiplier is not set
- **WHEN** a user completes a topup order paying 10 USD
- **THEN** the user's quota increases by 10 USD worth of quota (multiplier effectively 1)

#### Scenario: New orders only
- **GIVEN** topup USD multiplier is changed from 1 to 7
- **WHEN** a historical completed topup order paying 10 USD already credited 10 USD worth of quota
- **THEN** that historical record and its credited quota remain unchanged

### Requirement: Multiplier is admin-configurable and persisted
The system SHALL expose the topup USD multiplier as a system setting editable by administrators and persist it so the value survives restarts.

#### Scenario: Admin sets and reads multiplier
- **GIVEN** an administrator sets topup USD multiplier to 7
- **WHEN** the system setting is queried afterward
- **THEN** the returned multiplier is 7

#### Scenario: Multiplier survives restart
- **GIVEN** topup USD multiplier is set to 7 and the service restarts
- **WHEN** a new topup order is completed after restart
- **THEN** the multiplier of 7 is still applied to the credited quota

### Requirement: Test button simulates a topup
The system SHALL provide an administrator test button to simulate a topup order by a specified amount without invoking a real payment channel, crediting quota equal to amount × multiplier while recording the order as a simulated topup.

#### Scenario: Test button credits multiplied quota
- **GIVEN** topup USD multiplier is configured as 7
- **WHEN** an administrator triggers the test button with 10 USD
- **THEN** the user's quota increases by 10 USD worth of quota multiplied by 7 (i.e. equivalent to 70 USD of quota), and no real payment channel is invoked
