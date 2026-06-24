%-------------------------
% Resume in Latex
% Author : Jake Gutierrez
% Based off of: https://github.com/sb2nov/resume
% License : MIT
%------------------------

\documentclass[letterpaper,11pt]{article}

\usepackage{latexsym}
\usepackage[empty]{fullpage}
\usepackage{titlesec}
\usepackage{marvosym}
\usepackage[usenames,dvipsnames]{color}
\usepackage{verbatim}
\usepackage{enumitem}
\usepackage[hidelinks]{hyperref}
\usepackage{fancyhdr}
\usepackage[english]{babel}
\usepackage{tabularx}
\usepackage{fontawesome5}
\usepackage{multicol}
\setlength{\multicolsep}{-3.0pt}
\setlength{\columnsep}{-1pt}
\input{glyphtounicode}
\RequirePackage{fontawesome}



%----------FONT OPTIONS----------
% sans-serif
% \usepackage[sfdefault]{FiraSans}
% \usepackage[sfdefault]{roboto}
% \usepackage[sfdefault]{noto-sans}
% \usepackage[default]{sourcesanspro}

% serif
% \usepackage{CormorantGaramond}
% \usepackage{charter}


\pagestyle{fancy}
\fancyhf{} % clear all header and footer fields
\fancyfoot{}
\renewcommand{\headrulewidth}{0pt}
\renewcommand{\footrulewidth}{0pt}

% Adjust margins
\addtolength{\oddsidemargin}{-0.6in}
\addtolength{\evensidemargin}{-0.5in}
\addtolength{\textwidth}{1.19in}
\addtolength{\topmargin}{-.7in}
\addtolength{\textheight}{1.4in}

\urlstyle{same}

\raggedbottom
\raggedright
\setlength{\tabcolsep}{0in}

% Sections formatting
\titleformat{\section}{
  \vspace{-4pt}\scshape\raggedright\large\bfseries
}{}{0em}{}[\color{black}\titlerule \vspace{-5pt}]

% Ensure that generate pdf is machine readable/ATS parsable
\pdfgentounicode=1

%-------------------------
% Custom commands
\newcommand{\resumeItem}[1]{
  \item\small{
    {#1 \vspace{0pt}}
  }
}

\newcommand{\classesList}[4]{
    \item\small{
        {#1 #2 #3 #4 \vspace{-2pt}}
  }
}

\newcommand{\resumeSubheading}[4]{
  \vspace{-2pt}\item
    \begin{tabular*}{1.0\textwidth}[t]{l@{\extracolsep{\fill}}r}
      \textbf{#1} & \textbf{\small #2} \\
      \textit{\small#3} & \textit{\small #4} \\
    \end{tabular*}\vspace{-7pt}
}

\newcommand{\resumeSubSubheading}[2]{
    \item
    \begin{tabular*}{0.97\textwidth}{l@{\extracolsep{\fill}}r}
      \textit{\small#1} & \textit{\small #2} \\
    \end{tabular*}\vspace{-7pt}
}

\newcommand{\resumeProjectHeading}[2]{
    \item
    \begin{tabular*}{1.001\textwidth}{l@{\extracolsep{\fill}}r}
      \small#1 & \textbf{\small #2}\\
    \end{tabular*}\vspace{-7pt}
}

\newcommand{\resumeSubItem}[1]{\resumeItem{#1}\vspace{-4pt}}

\renewcommand\labelitemi{$\vcenter{\hbox{\tiny$\bullet$}}$}
\renewcommand\labelitemii{$\vcenter{\hbox{\tiny$\bullet$}}$}

\newcommand{\resumeSubHeadingListStart}{\begin{itemize}[leftmargin=0.0in, label={}]}
\newcommand{\resumeSubHeadingListEnd}{\end{itemize}}
\newcommand{\resumeItemListStart}{\begin{itemize}}
\newcommand{\resumeItemListEnd}{\end{itemize}\vspace{-5pt}}

%-------------------------------------------
%%%%%%  RESUME STARTS HERE  %%%%%%%%%%%%%%%%%%%%%%%%%%%%


\begin{document}

%----------HEADING----------
% \begin{tabular*}{\textwidth}{l@{\extracolsep{\fill}}r}
%   \textbf{\href{http://sourabhbajaj.com/}{\Large Sourabh Bajaj}} & Email : \href{mailto:sourabh@sourabhbajaj.com}{sourabh@sourabhbajaj.com}\\
%   \href{http://sourabhbajaj.com/}{http://www.sourabhbajaj.com} & Mobile : +1-123-456-7890 \\
% \end{tabular*}

\begin{center}
    {\Huge \scshape Faizan Hussain} \\ \vspace{7pt}
    \small \raisebox{-0.1\height}\faPhone\ 8860259776 ~ \href{mailto:faizanhussain2310@gmail.com}{\raisebox{-0.2\height}\faEnvelope\  \underline{faizanhussain2310@gmail.com}} ~ 
    \href{https://www.linkedin.com/in/faizanhussain2310/}{\raisebox{-0.2\height}\faLinkedin\ \underline{linkedin.com/in/faizanhussain2310}}  ~
    \href{https://github.com/faizanhussain2310}{\raisebox{-0.2\height}\faGithub\ \underline{github.com/faizanhussain2310}}
    \vspace{-8pt}
\end{center}


%-----------EDUCATION-----------
\vspace{-4pt}
\section{Education}
\vspace{3pt}
  \resumeSubHeadingListStart
    \resumeSubheading
      {Netaji Subhas University of Technology, India}{Aug 2021 -- June 2025}
      {B.Tech in Information Technology - 8.31 CGPA}{Delhi, India}
    \vspace{2pt}
    % \resumeSubheading
    %   {Dev Samaj Modern School}{2020}
    %   {Class 12 - 95.40\%}{Delhi, India}
    % \vspace{2pt}
    % \resumeSubheading
    %   {Dev Samaj Modern School}{2018}
    %   {Class 10 - 87.40\%}{Delhi, India}
  \resumeSubHeadingListEnd
  \vspace{-15pt}


% %------RELEVANT COURSEWORK-------
% \section{Relevant Coursework}
%     %\resumeSubHeadingListStart
%         % \begin{multicols}{1}
%             \begin{itemize}[itemsep=-5pt, parsep=3pt]
%                 \item\small Data Structures
%                 \item Software Methodology
%                 \item Algorithms Analysis
%                 \item Database Management
%                 \item Artificial Intelligence
%                 \item Internet Technology
%                 \item Systems Programming
%                 \item Computer Architecture
%             \end{itemize}
%         % \end{multicols}
%         % \vspace*{2.0\multicolsep}
%     %\resumeSubHeadingListEnd


%-----------EXPERIENCE-----------
\vspace{1pt}
\section{Experience}
  \resumeSubHeadingListStart

    % \resumeSubheading
    %   {Innovaccer}{July 2021 -- Present}
    %   {Software Development Engineer - 1}{}
    %   \resumeItemListStart
    %     \resumeItem{Worked on Patient360, an Innovaccer's application that provides a holistic view of the patient's data.}
    %     \resumeItem{Wrote 15+ efficient API's catering to multiple teams along with proper unit tests, logging and caching.}
    %     \resumeItem{Improved the response time of a few API's by 200\% through a series of optimization.}
    %     \resumeItem{Improved the total running time of a syncjob which syncs data from Elasticsearch to MongoDB by 50\% and made it more robust.}
    %     \resumeItem{Added several CI/CD stages in the existing pipeline to make the entire development and release process smooth.}
    %     \resumeItem{Adopted Multi-tenancy in a previously Single Tenant Saas application.}
    %     \resumeItem{Tech used: Python, Django, Pyramid, MongoDB, Elasticsearch, Redis, PyTest, Celery, Docker}
    %   \resumeItemListEnd

    \resumeSubheading
      {PhonePe}{July 2025 -- Present}
      {Software Development Engineer}{}
      \resumeItemListStart
        \resumeItem{Designed a centralized \textbf{application-layer interceptor} to handle \textbf{authentication (OTP/PIN)} and \textbf{request validation} across multiple \textbf{APIs}, reducing duplicated logic by 30\% and improving \textbf{login reliability} by 15\%.}
        \resumeItem{Implemented \textbf{application-side security enforcement mechanisms} to restrict access under \textbf{insecure runtime states}, improving overall \textbf{system compliance} and reducing \textbf{fraudulent access vectors}.}
        \resumeItem{Built \textbf{rate-limiting} and \textbf{request-throttling} logic to control \textbf{high-frequency API traffic} during peak market hours, improving \textbf{backend stability} and protecting \textbf{downstream services}.}
        \resumeItem{Developed and maintained a \textbf{production-grade SDK} to integrate \textbf{Share.Market features} into \textbf{PhonePe Consumer App}, contributing to a 30\% increase in \textbf{user acquisition}.}
        % \resumeItem{Added support to fetch server authorization code to Flutter's official Google Sign In package.}
    \resumeItemListEnd

    \resumeSubheading
      {PhonePe}{January 2025 -- June 2025}
      {Software Development Engineer Intern}{}
      \resumeItemListStart
        \resumeItem{Built and deployed \textbf{Swaggen}, a \textbf{cross-platform CLI tool} using \textbf{Java}, \textbf{Python}, and \textbf{OpenAPI Generator} to automate \textbf{service-layer code generation}, improving \textbf{developer productivity} by 20\% across teams.}
        \resumeItem{Automated \textbf{real-time metrics} and \textbf{operational reporting} by integrating \textbf{backend databases} with \textbf{Google Sheets} using \textbf{Python}, reducing \textbf{manual reporting effort} by 80\%+.}
        \resumeItem{Implemented \textbf{dynamic runtime configuration management} to enable \textbf{feature toggles} and \textbf{configuration updates} without \textbf{service redeployment}, improving \textbf{rollout safety} and \textbf{operational agility}.}
        % \resumeItem{Added support to fetch server authorization code to Flutter's official Google Sign In package.}
        % \resumeItem{\textbf{Tech Stack:} Swift, Python, Java}
    \resumeItemListEnd
    
  \resumeSubHeadingListEnd
\vspace{-10pt}

%-----------PROJECTS-----------
\vspace{-4pt}
\section{Projects}

    \vspace{-1pt}
    \resumeSubHeadingListStart
      \resumeProjectHeading
          {\textbf{\href{https://github.com/faizanhussain2310/GoRedis}{GoRedis \raisebox{-0.1\height}\faExternalLink}} $|$ \emph{Go}}{}
          \resumeItemListStart
            \resumeItem{Designed and implemented a \textbf{Redis-compatible in-memory datastore} in \textbf{Go}, supporting core data types (\textbf{Strings, Lists, Sets, Hashes, Sorted Sets}) and advanced structures including \textbf{Streams}, \textbf{Pub/Sub}, \textbf{Bitmaps}, and \textbf{HyperLogLog} for efficient cardinality estimation.}
            \resumeItem{Built \textbf{durable persistence} using \textbf{RDB snapshotting} and \textbf{Append-Only File (AOF)}, and implemented \textbf{Bloom Filters} to optimize memory usage and lookup performance under high-throughput workloads.}
            \resumeItem{Implemented \textbf{server-side Lua scripting} for \textbf{atomic execution} and added \textbf{Redis Sentinel}-style \textbf{high availability} with leader election, health checks, and automatic failover to improve fault tolerance.}
            % \resumeItem{ \href{https://github.com/faizanhussain2310/quick-meels-frontend}{\underline{\color{blue} Frontend Github Repository}} }
            % \resumeItem{ \href{https://github.com/faizanhussain2310/quick-meels-backend}{\underline{\color{blue} Backend Github Repository}} }
            % \resumeItem{The camera takes a video/image and that is sent to the backend service from the website. The video/image is then sent for processing to the celery workers where all the extraction and attributes finding happens.}
            % \resumeItem{Once the video/image is processed, the frontend receives all the extracted baggage and the details of other attributes.}
            % \resumeItem{Worked in a team of 6 and we were the runner up for this problem statement.}
          \resumeItemListEnd
          \vspace{-10pt}
          
       \resumeProjectHeading
          {\textbf{\href{https://github.com/ShwetaRoy17/TrialTechTransform}{NyaySanvad \raisebox{-0.1\height}\faExternalLink}} $|$ \emph{ReactJS, CSS, TailWind, Flutter, Nodejs, MongoDB}}{}
          \resumeItemListStart
            \resumeItem{Built a platform connecting \textbf{undertrial prisoners} with \textbf{pro bono lawyers}, \textbf{legal clinics}, and \textbf{legal aid organizations} to \textbf{streamline the bail process}.}
            \resumeItem{Designed \textbf{backend APIs} and \textbf{dashboards} to track \textbf{case status} and \textbf{workflow progress}, providing \textbf{real-time visibility} to \textbf{lawyers}, \textbf{judges}, and \textbf{prison authorities}.}
            \resumeItem{Implemented role-based access control (RBAC) and \textbf{workflow tracking} for \textbf{multi-stakeholder systems}}
            % \resumeItem{ \href{https://github.com/ShwetaRoy17/TrialTechTransform}{\underline{\color{blue} Github Repository}} }
          \resumeItemListEnd 
          \vspace{-10pt}
          
      % \resumeProjectHeading
      %     {\textbf{\href{https://expense-tracker-reactjs-a3ee3.web.app/}{Expense Tracker \raisebox{-0.1\height}\faExternalLink}} $|$ \emph{ReactJS, CSS}}{}
      %     \resumeItemListStart
      %       \resumeItem{Developed an innovative expense tracker tool.}
      %       \resumeItem{Leveraged the power of React Hooks to build a modern and intuitive interface which is providing a seamless and efficient expense tracking experience.}
      %       \resumeItem{Designed the tool to cater specifically to long-term expense tracking, allowing users to monitor and manage their expenses over a span of three years.}
      %       \resumeItem{ \href{https://github.com/faizanhussain2310/expense-tracker}{\underline{\color{blue} Github Repository}} }
      %     \resumeItemListEnd 
          % \vspace{-13pt}
      
      % \resumeProjectHeading
      % {\textbf{TimeTable} $|$ \emph{Java, Android, MVVM, SQLite}}{}
      % \resumeItemListStart
      %   \resumeItem{Android Application based on MVVM Architecture to manage School/University Timetable and Attendance.}
      % \resumeItemListEnd 
    \resumeSubHeadingListEnd
\vspace{-15pt}


%
%-----------PROGRAMMING SKILLS-----------
\vspace{12pt}

% \section{Technical Skills}
% \vspace{3pt}
%  \begin{itemize}[leftmargin=0.15in, label={}]
%     \small{\item{
%      \textbf{Languages}{: C, C++, Python, JavaScript, HTML, CSS, SQL \vspace{6pt}} \\ 
%      \textbf{Databases}{: MongoDB, MySQL, Firebase \vspace{6pt}} \\
%      \textbf{Technologies/Frameworks}{: React, Node.js, Express, Git \vspace{6pt}} \\
%      \textbf{Developer Tools}{: VS Code, Postman \vspace{6pt}} \\
%     }}
%  \end{itemize}
%  \vspace{-16pt}
% \vspace{4pt}

% \vspace{-5pt}
\section{Achievements}
\vspace{3pt}

    %\resumeSubHeadingListStart
        % \begin{multicols}{1}
            \begin{itemize}[parsep=3pt, itemsep=-5pt]
                % \item Got rank 361 in Codeforces Round 835.  \vspace{6pt}
                \item \textbf{Expert} (Max Rating: \textbf{1671}) on \href{https://codeforces.com/profile/faizanhussain123}{\underline{\color{blue} CodeForces}} \vspace{6pt}
                \item \textbf{Guardian} (Max Rating: \textbf{2300}) on \href{https://leetcode.com/faizanhussain2310/}{\underline{\color{blue} Leetcode}} \vspace{6pt}
                \item \textbf{4-Star Coder} (Max Rating: \textbf{1968}) on \href{https://www.codechef.com/users/faizan2310}{\underline{\color{blue} Codechef}} \vspace{6pt}
                % \item Have solved more than 800+ problems on \href{https://leetcode.com/faizanhussain2310/}{\underline{\color{blue} Leetcode}} \vspace{6pt}
                \item \textbf{ICPC Asia Kanpur Regional Contest 2024} — \textbf{All India Rank 31}
                \href{https://drive.google.com/file/d/1kqqsyVUYsBkVdx4Iet8wBeHfWp0Foefj/view}{\underline{\color{blue} Certificate}}
                \vspace{6pt}
                \item \textbf{Semi Finalist}, \textbf{HackOn with Amazon} – Season 4
                \vspace{6pt}
                \item Awarded \textbf{“The Titan”} — \textbf{Top 75 coders} in \textbf{HackOn with Amazon} – Season 4
                \href{https://drive.google.com/file/d/1FvtnMIK3hV3D6ffcODnHwpdBGDKGiek_/view}{\underline{\color{blue} Certificate}}
                \vspace{6pt}
                \item \textbf{Global Rank 361} (\textbf{AIR 50}) — \textbf{Codeforces Round 835}
                \vspace{6pt}
                \item \textbf{Global Rank 320} (\textbf{AIR 75}) — \textbf{LeetCode Weekly Contest 400}
                \vspace{6pt}
                % \item Artificial Intelligence
                % \item Internet Technology
                % \item Systems Programming
                % \item Computer Architecture
            \end{itemize}
        % \end{multicols}
        % \vspace*{2.0\multicolsep}
    %\resumeSubHeadingListEnd

% %-----------INVOLVEMENT---------------
% \section{Achievements}
%     \resumeSubHeadingListStart
%         \resumeSubheading{Fraternity}{Spring 2020 -- Present}{President}{University Name}
%             \resumeItemListStart
%                 \resumeItem{Achieved a 4 star fraternity ranking by the Office of Fraternity and Sorority Affairs (highest possible ranking).}
%                 \resumeItem{Managed executive board of 5 members and ran weekly meetings to oversee progress in essential parts of the chapter.}
%                 \resumeItem{Led chapter of 30+ members to work towards goals that improve and promote community service, academics, and unity.}
%             \resumeItemListEnd
        
%     \resumeSubHeadingListEnd


\end{document}
