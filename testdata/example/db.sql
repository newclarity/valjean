-- MySQL dump 10.13  Distrib 8.0.36, for Linux (x86_64)
--
-- Host: localhost    Database: example
/*!40101 SET NAMES utf8mb4 */;
DROP TABLE IF EXISTS `wp_posts`;
INSERT INTO `wp_posts` VALUES (1,1,'2020-01-02 09:30:00','2020-01-02 14:30:00','Welcome to <strong>Example</strong>.&nbsp; This is the first post.\n\n[caption id="attachment_10" align="alignright" width="300"]<a href="http://example.test/wp-content/uploads/2020/01/pic.png"><img class="size-medium wp-image-10" src="http://example.test/wp-content/uploads/2020/01/pic.png" alt="A pixel" width="300" height="300" /></a> A pixel[/caption]\n\nSee <a href="http://example.test/2019/oldpostundashed/">my old post</a> and <a href="https://www.example.test/about/team/">the team</a>.\n\n[code lang="go"]\nfunc main() {\n\tif x < 1 && y > 2 {\n\t}\n}\n[/code]\n\nIt\'s "quoted" and has a backslash \\ in it.','Hello World','A short <em>hand-written</em> excerpt &amp;#8217;s here.','publish','open','open','','hello-world','','','2020-02-01 10:00:00','2020-02-01 10:00:00','',0,'http://example.test/?p=1',0,'post','',0),(2,1,'2019-05-06 08:00:00','2019-05-06 13:00:00','Posts from an old import kept their slug squeezed together.\n\nA <a href="/blog/2020/hello-world/">link through a redirect rule</a>.','Old Post Undashed','','publish','open','open','','oldpostundashed','','','2019-05-06 13:00:00','2019-05-06 13:00:00','',0,'http://example.test/?p=2',0,'post','',0),(3,1,'2018-01-01 00:00:00','2018-01-01 05:00:00','<p>About us.</p>','About','','publish','open','open','','about','','','2018-01-01 05:00:00','2018-01-01 05:00:00','',0,'http://example.test/?page_id=3',0,'page','',0),(4,1,'2018-01-02 00:00:00','2018-01-02 05:00:00','<h2>Team</h2>\n<ul>\n<li>Ada</li>\n<li>Linus</li>\n</ul>','Team','','publish','open','open','','team','','','2018-01-02 05:00:00','2018-01-02 05:00:00','',3,'http://example.test/?page_id=4',0,'page','',0),(5,1,'2021-03-03 00:00:00','2021-03-03 05:00:00','Not finished.','Draft Post','','draft','open','open','','draft-post','','','2021-03-03 05:00:00','2021-03-03 05:00:00','',0,'http://example.test/?p=5',0,'post','',0),(6,1,'2021-04-04 12:00:00','2021-04-04 16:00:00','This post is in the database but missing from the WXR export.','Dump Only','','publish','open','open','','dump-only','','','2021-04-04 16:00:00','2021-04-04 16:00:00','',0,'http://example.test/?p=6',0,'post','',0),(10,1,'2020-01-02 09:00:00','2020-01-02 14:00:00','','pic','','inherit','open','open','','pic','','','2020-01-02 14:00:00','2020-01-02 14:00:00','',1,'http://example.test/wp-content/uploads/2020/01/pic.png',0,'attachment','image/png',0),(11,1,'2020-01-03 00:00:00','2020-01-03 05:00:00','','Hello World','','inherit','open','open','','1-revision-v1','','','2020-01-03 05:00:00','2020-01-03 05:00:00','',1,'http://example.test/?p=11',0,'revision','',0);
CREATE TABLE `wp_postmeta` (
  `meta_id` bigint unsigned NOT NULL AUTO_INCREMENT,
  `post_id` bigint unsigned NOT NULL DEFAULT '0',
  `meta_key` varchar(255) DEFAULT NULL,
  `meta_value` longtext,
  PRIMARY KEY (`meta_id`)
) ENGINE=InnoDB;
INSERT INTO `wp_postmeta` VALUES (1,1,'_thumbnail_id','10'),(2,10,'_wp_attached_file','2020/01/pic.png'),(3,1,'_wp_old_slug','hello'),(4,1,'_edit_lock',NULL);
INSERT INTO `wp_options` (`option_id`, `option_name`, `option_value`, `autoload`) VALUES
(1,'siteurl','http://example.test','yes'),
(2,'home','http://example.test','yes'),
(3,'blogname','Example','yes'),
(4,'permalink_structure','/%year%/%postname%/','yes'),
(5,'category_base','','yes'),
(6,'tag_base','','yes'),
(7,'upload_path','','yes');
INSERT INTO `wp_terms` VALUES (1,'Uncategorized','uncategorized',0),(2,'News &amp; Notes','news',0),(3,'Go','go',0);
INSERT INTO `wp_term_taxonomy` VALUES (1,1,'category','',0,1),(2,2,'category','',0,1),(3,3,'post_tag','',0,1),(4,99,'post_tag','',0,0);
INSERT INTO `wp_term_relationships` VALUES (1,2,0),(1,3,0),(1,4,0),(2,1,0),(6,2,0);
INSERT INTO `wp_comments` VALUES (1,1,'Alice','alice@example.test','https://alice.example.test','127.0.0.1','2020-01-03 10:00:00','2020-01-03 15:00:00','Nice post!\nSecond line.',0,'1','UA','comment',0,0),(2,1,'Bob','bob@example.test','','127.0.0.1','2020-01-03 11:00:00','2020-01-03 16:00:00','Thanks, Alice.',0,'1','UA','',1,0),(3,1,'Spammer','spam@example.test','http://spam.example','127.0.0.1','2020-01-04 11:00:00','2020-01-04 16:00:00','Buy now',0,'spam','UA','',0,0);
INSERT INTO `other_table` VALUES (1,'not WordPress');
INSERT INTO `wp_users` VALUES (1,'admin','$P$Bnotarealhashnotarealhash00','jane-doe','jane@example.test','','2018-01-01 00:00:00','',0,'Jane Doe');
