alter table quizzes drop constraint quizzes_source_check;
alter table quizzes add constraint quizzes_source_check check(source in ('manual','excel','document','ai_text','ai_topic','ai_files','clone','cards'));
