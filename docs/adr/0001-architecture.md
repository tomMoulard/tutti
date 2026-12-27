# 1. Architecture

The hub is one Go program with one Postgres database. Clients use one API that is generated from `proto/`. Each network is a connector behind one contract. The approved plan compares the parts in detail: Go, Connect, Postgres, River (the job queue), Expo, and later Synapse, mautrix, and LiveKit.

An agent must be able to test each function without an account or a phone. Thus the first connector is a simulation, and every later connector must pass the same contract tests.

The contract has only the operations that the hub uses today. Attachments, reactions, typing, and history come with the first real network that has them.
