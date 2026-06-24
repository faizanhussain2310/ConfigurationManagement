# Unified Ingestion Layer (UIL) — Implementation & Context

> Source: https://confluence.phonepe.com/spaces/IC/pages/113670631/Unified+Ingestion+Layer+-+App
> Infra Core — Owner: Shweta Trivedi (Lead), Siddhesh Jadhav (Dev)
> Backend POCs: Saurabh Pande (Garfield), Naman Jain (Foxtrot)

---

## Overview

UIL is a **centralized client-side SDK** that sits between multiple data generators (analytics, performance, ML inference, etc.) and their respective backend consumers. Instead of each generator independently deciding when and how to flush data, UIL owns the flush lifecycle — batching, merging, encrypting, and intelligently scheduling outgoing data packets.

> **One-line thesis:** "Every data generator in the app was independently calling its own backend. UIL replaces N independent flush cycles with one intelligent, batched, pre-requisite-aware ingestion pipeline."

---

## Problem Statement

Before UIL, each data generator in the PhonePe app had its own flush mechanism:

| Problem | Impact |
|---------|--------|
| No central control on flush policies | Each generator flushed independently — no coordination on timing or conditions |
| Data duplication | Same event sent to multiple datasources = multiple redundant network calls |
| No flush intelligence | Generators flushed regardless of app state (foreground/background), user state (logged in/out), or device health (RAM/memory) |
| N network calls per session | Each of Foxtrot, Dash, Mystique, Edge made separate HTTP calls — compounding network overhead |

---

## What is UIL?

UIL operates at two layers:

### Client (iOS + Android SDK)
A single SDK that:
- Registers all data generators as producers
- Owns flush scheduling based on pre-requisite conditions
- Batches and merges data packets before sending
- Applies encryption where required (per sensitivity tag)
- Exposes a configurable API for generators to define their flush requirements

### Backend
Receives unified batched payloads and routes them to the correct consumer services (Foxtrot, Garfield, Lucy, etc.) based on the `category` and `owner-metadata` in each data packet.

---

## Architecture

```
┌─────────────────────────────────────────────────────┐
│                    App Layer                         │
│                                                      │
│  Foxtrot    Dash    Mystique    Edge    SensorModule  │
│  (analytics)(perf)  (ML/PII)  (infer)   (future)    │
└────────────────────────┬────────────────────────────┘
                         │ DataPackets
                         ▼
┌─────────────────────────────────────────────────────┐
│              UIL Client SDK                          │
│                                                      │
│  ┌─────────────────┐    ┌───────────────────────┐   │
│  │ Pre-Req Listener│    │   Ingestion Manager   │   │
│  │ - User State    │───▶│  - Batch & Merge      │   │
│  │ - App State     │    │  - Encrypt if needed  │   │
│  │ - Device Health │    │  - Schedule flush     │   │
│  └─────────────────┘    └───────────┬───────────┘   │
│                                     │               │
│         ┌───────────────────────────┘               │
│         │       Validators                          │
│         │   - Packet size limits                    │
│         │   - Sensitivity checks                    │
└─────────┼───────────────────────────────────────────┘
          │ Single batched HTTP call
          ▼
┌─────────────────────────────────────────────────────┐
│              UIL Backend                             │
│  Routes packets to: Foxtrot / Garfield / Lucy /      │
│  Mystique consumer / Edge consumer                   │
└─────────────────────────────────────────────────────┘
```

---

## Data Generators

| Generator | Data Type | Sensitivity | Pre-requisites |
|-----------|-----------|-------------|----------------|
| **Foxtrot** | Analytics events | PII-Sensitive | Background |
| **Dash** | Performance metrics | Not-Sensitive | Background |
| **Mystique** | Location, SMS, ML inferences | Transfer-Sensitive | Login + Background |
| **Edge** | ML inference outputs | PII-Sensitive | Login + Memory Available |
| **SensorModule** | Sensor data | TBD | Future |

---

## Data Packet Structure

Every data packet has the same envelope regardless of generator:

```json
{
  "metadata": {
    "sensitivity": "PII | Transfer-Sensitive | Access-Sensitive | Not-Sensitive",
    "category": "analytics | dash | mystique | edge-inference-output | ...",
    "owner-metadata": {
      "destination": "table-name",
      "key": "encryption-key-if-needed"
    },
    "priority": "high | normal | low"
  },
  "dps": [
    { "eventName": "event1", "...": "..." },
    { "eventName": "event2", "...": "..." }
  ]
}
```

### Metadata Tags

**Tag 1 — Sensitivity**
Controls whether the request body is encrypted:
- `Transfer-Sensitive` → request body must be encrypted (e.g., Mystique — location, SMS)
- `Access-Sensitive` → only registered owner services can read (no current use-case)
- `PII-Sensitive` → contains personally identifiable info (e.g., Foxtrot — userID in events)
- `Not-Sensitive` → plain text, no restrictions (e.g., Dash performance metrics)

**Tag 2 — Category**
Identifies the subscriber/consumer at backend. The backend routes the packet to the service registered for that category.

**Tag 3 — Owner Metadata**
Consumer-specific routing info. Example: Foxtrot uses `destination` to specify which database table to insert events into.

**Tag 4 — Priority**
Helps IngestionManager prioritize flushes. (Prioritisation logic: future implementation)

---

## Merging Logic

UIL merges compatible packets to reduce network calls:

### Case 1: Same sensitivity level
Two Mystique packets → merged into one `Transfer-Sensitive` packet with all datapoints combined.

### Case 2: Transfer-Sensitive + Non-Transfer-Sensitive
Cannot merge into one encrypted body (would encrypt non-sensitive data unnecessarily). UIL sends them as **separate packets in the same request array**:

```json
[
  {
    "metadata": { "sensitivity": "Transfer-Sensitive", "category": "mystique" },
    "datapoints": [ /* mystique events */ ]
  },
  {
    "metadata": { "sensitivity": "PII", "category": "analytics" },
    "dps": [ /* foxtrot events */ ]
  }
]
```

---

## Execution Flow

### Key Entities

**1. Pre-Requisite Enums**
```
User-State:    Logged-In | Logged-Out | User-Swapped
App-State:     Foreground | Background
Device-Health: RAM-Level | Memory-Level
```

**2. Category → Pre-Req Registry**
| Category | Required Conditions |
|----------|-------------------|
| Foxtrot | Background |
| Dash | Background |
| Mystique | Login + Background |
| Edge Inference | Login + Memory Available |

**3. Pre-Requisite Listener**
- Subscribes to app lifecycle events (foreground/background), user session events, device health signals
- When conditions are met for a category → notifies Ingestion Manager

**4. Ingestion Manager**
- On notification from Pre-Req Listener: pulls pending data packets for eligible categories
- Runs pre-processing: builds packets, applies sensitivity tags, merges compatible packets
- Applies encryption for `Transfer-Sensitive` packets
- Hands off to HTTP layer for flushing

**5. Validators**
- Enforces data packet size limits
- Validates sensitivity constraints before merging

---

## Flush Flow (Step by Step)

```
1. Generator produces DataPoints → stores in local persistence
2. Pre-Req Listener detects conditions met (e.g., app goes to background + user logged in)
3. Pre-Req Listener notifies Ingestion Manager: "Mystique + Foxtrot eligible"
4. Ingestion Manager pulls pending DataPoints for eligible categories
5. Builds DataPackets with correct metadata (sensitivity, category, owner-metadata)
6. Merges compatible packets (same sensitivity level)
7. Encrypts Transfer-Sensitive packets
8. Single HTTP call to UIL backend with array of packets
9. Backend routes each packet to its registered consumer service
```

---

## Key Design Decisions

### Why a single SDK instead of N independent flushers?
- Reduces total network calls per session (N calls → 1 call with merged body)
- Enables intelligent scheduling (don't flush during critical user interactions)
- Central point for encryption, validation, size limits — no duplication per generator

### Why metadata-driven routing instead of hardcoded consumers?
- Adding a new generator = register category + pre-reqs. No SDK change.
- Backend routing is configuration-driven — new consumer subscribes to a category

### Why not encrypt everything?
- Encryption adds CPU cost and increases payload size
- Only `Transfer-Sensitive` data (Mystique) requires encryption
- `PII-Sensitive` data (Foxtrot) is protected by HTTPS + backend access controls — no payload encryption needed

### Foxtrot Owner-Metadata Pattern
Different Foxtrot events go to different tables. Instead of the app maintaining event→table mapping (fragile, needs app release for changes), each data packet carries `owner-metadata.destination`. Foxtrot backend routes to the right table. Future events can change routing without an app release.

---

## My Contribution

> **TODO: Fill in your specific contribution**
>
> Possible contributions (confirm which applies):
> - Onboarded Share.Market analytics (Foxtrot generator) to UIL
> - Implemented the client-side SDK integration for iOS
> - Contributed to the Android implementation
> - Worked on a specific generator (Foxtrot / Dash / Edge)
> - Implemented pre-requisite checks or flush scheduling logic

---

## Impact

| Metric | Before UIL | After UIL |
|--------|-----------|-----------|
| Network calls per session (data) | N calls (one per generator) | 1 batched call |
| Flush intelligence | None — each generator flushed independently | Pre-req aware (app state, user state, device health) |
| Encryption | Per-generator, inconsistent | Centralized, sensitivity-tag driven |
| Onboarding new generator | Build own flush infra | Register + define pre-reqs |

---

## Tech Stack

### Client (iOS + Android)
- Swift (iOS) / Kotlin (Android)
- Local persistence per generator
- AES encryption for Transfer-Sensitive payloads
- Configurable flush policies

### Backend
- Kafka for async event routing to consumers
- Consumers: Foxtrot, Garfield (real-time), Lucy (fine-grained analysis)
- ETL layer between Kafka and consumers
- Schema validation per data category

---

## Interview Talking Points

#### "What's a data generator in this context?"
> "Any module in the app that produces data to be sent to a backend consumer. Foxtrot produces analytics events, Dash produces performance metrics, Mystique produces location and SMS signals. Before UIL, each had its own HTTP client and flush schedule."

#### "How does UIL decide when to flush?"
> "Pre-requisite checks. Each data category registers what conditions must be true before it can flush — e.g., Mystique requires the user to be logged in AND the app to be in background. A Pre-Req Listener subscribes to app lifecycle and user session events. When conditions are met, it signals the Ingestion Manager to start the flush pipeline for eligible categories."

#### "How does merging work?"
> "Packets with the same sensitivity level can be merged into a single request body. Transfer-Sensitive can't merge with non-Transfer-Sensitive without encrypting the whole body unnecessarily — so they go as separate items in an array but in the same HTTP call. Net result: one network call per flush cycle instead of N."

#### "What's your metric for impact?"
> "Reduced total data-related network calls per session from N (one per generator per flush trigger) to 1 batched call. Also reduced unnecessary flushes during foreground usage — generators previously flushed immediately on data generation."
