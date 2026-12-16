-- When this device last started (or resumed) probing a peer. An outage it
-- records for that peer never starts earlier: time this device was itself
-- asleep or stopped says nothing about the peer.
ALTER TABLE peer_state ADD COLUMN watch_since INTEGER NOT NULL DEFAULT 0;
