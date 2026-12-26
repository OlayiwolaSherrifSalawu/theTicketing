-- Friendships. One row per pair, whoever asked first; it counts once status
-- is 'accepted'. A declined request is kept so the same person can't ask
-- again and again.
CREATE TABLE friendships (
    requester UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    addressee UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    status    VARCHAR(10) NOT NULL DEFAULT 'pending'
        CONSTRAINT friendships_status_known CHECK (status IN ('pending', 'accepted', 'declined')),
    asked_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (requester, addressee),
    CONSTRAINT friendships_not_self CHECK (requester <> addressee)
);
CREATE UNIQUE INDEX friendships_pair_idx ON friendships (LEAST(requester, addressee), GREATEST(requester, addressee));
CREATE INDEX friendships_addressee_idx ON friendships (addressee);

-- Invitations from one friend to another. invite_token is the private
-- event's link as it was when the invitation was sent, so replacing the link
-- withdraws it; it is empty for a public event.
CREATE TABLE event_invites (
    event_id     UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    sender       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    recipient    UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    invite_token TEXT NOT NULL DEFAULT '',
    sent_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    dismissed    BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (event_id, sender, recipient)
);
CREATE INDEX event_invites_recipient_idx ON event_invites (recipient);
CREATE INDEX event_invites_sender_idx ON event_invites (sender);

-- Whether friends can see which events someone is going to.
ALTER TABLE users ADD COLUMN shares_attendance BOOLEAN NOT NULL DEFAULT true;
