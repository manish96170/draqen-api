-- jobs is governed by system grants; issues and members are tenant tables the system role never touches.
CREATE TABLE jobs (id int);
ALTER TABLE jobs ENABLE ROW LEVEL SECURITY;
ALTER TABLE issues ENABLE ROW LEVEL SECURITY;
ALTER TABLE members ENABLE ROW LEVEL SECURITY;
GRANT SELECT (id), UPDATE (state) ON jobs TO draqen_system;
GRANT SELECT ON issues TO draqen_app;
GRANT EXECUTE ON FUNCTION ops.x(uuid) TO draqen_system;
