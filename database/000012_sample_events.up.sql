-- Sample events are made up, to show what the site does, and can't be booked.
ALTER TABLE events ADD COLUMN sample BOOLEAN NOT NULL DEFAULT false;
UPDATE events SET sample = true
WHERE organizer_id IN (SELECT id FROM users WHERE email_address = 'demo-organizer@theticketing.invalid');
